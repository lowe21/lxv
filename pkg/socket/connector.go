package socket

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/redis/go-redis/v9"

	"github.com/gogf/gf/v2/frame/g"
)

var (
	addClientScript = redis.NewScript(`
local nodeID = redis.call('HGET', KEYS[1], ARGV[1])
local token = ''
if nodeID and nodeID ~= ARGV[2] then
    token = redis.call('HGET', ARGV[5] .. nodeID, ARGV[1]) or ''
end
redis.call('HSET', KEYS[1], ARGV[1], ARGV[2])
redis.call('HSET', KEYS[2], ARGV[1], ARGV[3])
redis.call('EXPIRE', KEYS[2], ARGV[4])
return {nodeID or '', token}
`)
	renewClientsScript = redis.NewScript(`
local nodeID = ARGV[1]
local ttl = ARGV[2]
for i = 3, #ARGV, 2 do
    local clientID = ARGV[i]
    local owner = redis.call('HGET', KEYS[2], clientID)
    if not owner or owner == nodeID then
        redis.call('HSETNX', KEYS[1], clientID, ARGV[i + 1])
        if not owner then
            redis.call('HSETNX', KEYS[2], clientID, nodeID)
        end
    end
end
redis.call('EXPIRE', KEYS[1], ttl)
return 1
`)
	deleteClientScript = redis.NewScript(`
local token = redis.call('HGET', KEYS[2], ARGV[1])
if token and token == ARGV[3] then
    if redis.call('HGET', KEYS[1], ARGV[1]) == ARGV[2] then
        redis.call('HDEL', KEYS[1], ARGV[1])
    end
    redis.call('HDEL', KEYS[2], ARGV[1])
    return 1
end
return 0
`)
	deleteNodeClientScript = redis.NewScript(`
local deleted = 0
for i = 1, #ARGV, 2 do
    local clientID = ARGV[i]
    local nodeID = ARGV[i + 1]
    if redis.call('HGET', KEYS[1], clientID) == nodeID and redis.call('HEXISTS', KEYS[2], clientID) == 0 then
        redis.call('HDEL', KEYS[1], clientID)
        deleted = deleted + 1
    end
end
return deleted
`)
)

type Connector struct {
	*Socket
	clients map[string]map[string]*Client
	rwMutex sync.RWMutex
}

func (c *Connector) GetClient(clientID string, group ...string) (client *Client) {
	c.rwMutex.RLock()
	defer c.rwMutex.RUnlock()

	return c.clients[c.groupName(group...)][clientID]
}

func (c *Connector) GetClients(group ...string) (clients map[string]*Client) {
	c.rwMutex.RLock()
	defer c.rwMutex.RUnlock()

	origClients := c.clients[c.groupName(group...)]
	clients = make(map[string]*Client, len(origClients))
	maps.Copy(clients, origClients)

	return
}

func (c *Connector) AddClient(ctx context.Context, client *Client) (err error) {
	c.rwMutex.Lock()
	values, err := addClientScript.Run(ctx, c.redis.Client().(redis.UniversalClient), []string{
		c.groupKey(client.group),
		c.groupNodeKey(c.options.NodeID, client.group),
	}, client.id, c.options.NodeID, client.token, int64(c.options.NodeTTL.Seconds()), c.groupNodeKey("", client.group)).StringSlice()
	if err != nil {
		c.rwMutex.Unlock()
		return
	}

	clients := c.clients[client.group]
	if clients == nil {
		clients = make(map[string]*Client)
		c.clients[client.group] = clients
	}
	origClient := clients[client.id]
	if origClient != client {
		clients[client.id] = client
	}
	c.rwMutex.Unlock()

	nodeID, token := values[0], values[1]

	if nodeID != "" && nodeID != c.options.NodeID && token != "" {
		if err := c.broadcaster.Close(ctx, []byte("already connected elsewhere"), nodeID, []string{client.id}, map[string]string{
			client.id: token,
		}, client.group); err != nil {
			g.Log().Errorf(ctx, "close client error, %v", err)
		}
	}

	if origClient != nil && origClient != client {
		origClient.Close([]byte("already connected elsewhere"))
	}

	return
}

func (c *Connector) RenewClients(ctx context.Context, group string) (err error) {
	group = c.groupName(group)
	c.rwMutex.RLock()
	clients := make([]*Client, 0, len(c.clients[group]))
	for _, client := range c.clients[group] {
		clients = append(clients, client)
	}
	c.rwMutex.RUnlock()
	if len(clients) == 0 {
		return
	}

	redisClient := c.redis.Client().(redis.UniversalClient)
	keys := []string{c.groupNodeKey(c.options.NodeID, group), c.groupKey(group)}
	args := make([]any, 2, min(c.options.RenewBatchSize, len(clients))*2+2)
	args[0], args[1] = c.options.NodeID, int64(c.options.NodeTTL.Seconds())

	for chunk := range slices.Chunk(clients, c.options.RenewBatchSize) {
		if err = ctx.Err(); err != nil {
			return
		}

		c.rwMutex.RLock()
		args = args[:2]
		for _, client := range chunk {
			if c.clients[group][client.id] == client {
				args = append(args, client.id, client.token)
			}
		}
		if len(args) > 2 {
			err = renewClientsScript.Run(ctx, redisClient, keys, args...).Err()
		}
		c.rwMutex.RUnlock()
		if err != nil {
			return
		}
	}

	return
}

func (c *Connector) DeleteClient(client *Client) (err error) {
	c.rwMutex.Lock()
	isDeleted := false
	if clients := c.clients[client.group]; clients != nil {
		if clients[client.id] == client {
			delete(clients, client.id)
			if len(clients) == 0 {
				delete(c.clients, client.group)
			}
			isDeleted = true
		}
	}
	c.rwMutex.Unlock()

	if isDeleted {
		err = deleteClientScript.Run(context.Background(), c.redis.Client().(redis.UniversalClient), []string{
			c.groupKey(client.group),
			c.groupNodeKey(c.options.NodeID, client.group),
		}, client.id, c.options.NodeID, client.token).Err()
	}

	return
}

func (c *Connector) GetGroups() (groups []string) {
	c.rwMutex.RLock()
	defer c.rwMutex.RUnlock()

	groups = make([]string, 0, len(c.clients))
	for group := range c.clients {
		groups = append(groups, group)
	}

	return
}

func (c *Connector) GetNodeIDs(ctx context.Context, clientIDs []string, group ...string) (nodeIDs []string, err error) {
	value, err := c.redis.HMGet(ctx, c.groupKey(group...), clientIDs...)
	if err != nil {
		return
	}

	return value.Strings(), nil
}

func (c *Connector) GetNodeActiveClientIDs(ctx context.Context, nodeID string, clientIDs []string, group ...string) (activeClientIDs []string, err error) {
	value, err := c.redis.HMGet(ctx, c.groupNodeKey(nodeID, group...), clientIDs...)
	if err != nil {
		return
	}

	data := value.Strings()

	activeClientIDs = make([]string, 0, len(clientIDs))
	for index, clientID := range clientIDs {
		if index < len(data) && data[index] != "" {
			activeClientIDs = append(activeClientIDs, clientID)
		}
	}

	return
}

func (c *Connector) DeleteNodeClients(ctx context.Context, nodeID string, clientIDs []string, group ...string) (err error) {
	args := make([]any, 0, len(clientIDs)*2)
	for _, clientID := range clientIDs {
		args = append(args, clientID, nodeID)
	}

	return deleteNodeClientScript.Run(ctx, c.redis.Client().(redis.UniversalClient), []string{
		c.groupKey(group...),
		c.groupNodeKey(nodeID, group...),
	}, args...).Err()
}

func (c *Connector) groupName(group ...string) (name string) {
	name = c.options.DefaultClientGroup
	if len(group) > 0 && group[0] != "" {
		name = group[0]
	}

	return
}

func (c *Connector) groupKey(group ...string) (key string) {
	return c.options.RedisKeyPrefix + ":client:" + c.groupName(group...)
}

func (c *Connector) groupNodeKey(nodeID string, group ...string) (key string) {
	return c.options.RedisKeyPrefix + ":client:" + c.groupName(group...) + ":node:" + nodeID
}
