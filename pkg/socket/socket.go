package socket

import (
	"context"
	"sync"
	"sync/atomic"
	"uuid"

	"github.com/gorilla/websocket"

	"github.com/gogf/gf/v2/database/gredis"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"

	"github.com/lowe21/lxv/pkg/errcode"
)

type Socket struct {
	options     *Options
	upgrader    websocket.Upgrader
	redis       *gredis.Redis
	register    *Register
	connector   *Connector
	broadcaster *Broadcaster
	ctx         context.Context
	cancel      context.CancelFunc
	mutex       sync.Mutex
	rwMutex     sync.RWMutex
	wg          sync.WaitGroup
	started     atomic.Bool
	onConnect   atomic.Pointer[ClientCallback]
	onClose     atomic.Pointer[ClientCallback]
}

func (s *Socket) Start() {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.rwMutex.Lock()
	defer s.rwMutex.Unlock()

	if !s.started.Load() {
		ctx, cancel := context.WithCancel(context.Background())
		if err := s.register.AddNode(ctx); err != nil {
			cancel()
			panic(err)
		}

		s.ctx, s.cancel = ctx, cancel
		s.started.Store(true)

		s.wg.Go(func() {
			s.register.Heartbeat(ctx)
		})
		s.wg.Go(func() {
			s.broadcaster.Subscribe(ctx)
		})
	}
}

func (s *Socket) Connect(request *ghttp.Request, clientID string, group ...string) (err error) {
	s.rwMutex.RLock()
	defer s.rwMutex.RUnlock()

	if !s.started.Load() {
		return errcode.New(errcode.ErrInvalidRequest, "socket is not started")
	}

	if clientID == "" {
		return errcode.New(errcode.ErrInvalidRequest, "client id is empty")
	}

	conn, err := s.upgrader.Upgrade(request.Response.Writer, request.Request, nil)
	if err != nil {
		return
	}

	client := &Client{
		Socket: s,
		conn:   conn,
		id:     clientID,
		token:  uuid.NewV4().String(),
		group:  s.connector.groupName(group...),
		input:  make(chan []byte, s.options.InputQueueSize),
		output: make(chan []byte, s.options.OutputQueueSize),
		done:   make(chan struct{}),
	}

	ctx := request.GetCtx()
	client.ctx, client.cancel = context.WithCancel(context.WithoutCancel(ctx))

	if err = s.connector.AddClient(ctx, client); err != nil {
		client.Close([]byte("connect failed"))
	} else {
		client.Start()
		client.Send(Message(client.id, "connect", "connect succeed"))
	}

	return
}

func (s *Socket) OnConnect(callback ClientCallback) {
	if callback != nil {
		s.onConnect.Store(&callback)
	} else {
		s.onConnect.Store(nil)
	}
}

func (s *Socket) OnClose(callback ClientCallback) {
	if callback != nil {
		s.onClose.Store(&callback)
	} else {
		s.onClose.Store(nil)
	}
}

func (s *Socket) Stop() {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.rwMutex.Lock()
	if !s.started.Load() {
		s.rwMutex.Unlock()
		return
	}
	s.started.Store(false)
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.rwMutex.Unlock()

	for _, group := range s.connector.GetGroups() {
		for _, client := range s.connector.GetClients(group) {
			client.Close([]byte("shutdown"))
		}
	}

	s.wg.Wait()

	if err := s.register.DeleteNode(); err != nil {
		g.Log().Errorf(s.ctx, "unregister node error, %v", err)
	}
}
