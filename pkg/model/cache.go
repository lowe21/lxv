package model

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"github.com/gogf/gf/v2/container/gset"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/util/gconv"
)

type cacheInvalidator struct {
	keys    map[string]map[string]struct{}
	rwMutex sync.RWMutex
}

func (c *cacheInvalidator) GetKeys(group string) (keys []string) {
	c.rwMutex.RLock()
	defer c.rwMutex.RUnlock()

	keys = make([]string, 0, len(c.keys[group]))
	for key := range c.keys[group] {
		keys = append(keys, key)
	}

	return
}

func (c *cacheInvalidator) SetKey(group, key string) {
	if key != "" {
		c.rwMutex.Lock()
		defer c.rwMutex.Unlock()

		if c.keys == nil {
			c.keys = make(map[string]map[string]struct{})
		}
		if c.keys[group] == nil {
			c.keys[group] = make(map[string]struct{})
		}
		c.keys[group][key] = struct{}{}
	}
}

func (c *cacheInvalidator) DeleteKeys(group string, keys []string) {
	c.rwMutex.Lock()
	defer c.rwMutex.Unlock()

	for _, key := range keys {
		delete(c.keys[group], key)
	}
	if len(c.keys[group]) == 0 {
		delete(c.keys, group)
	}
}

func (c *cacheInvalidator) Flush(ctx context.Context, db gdb.DB) {
	group := db.GetGroup()
	keys := c.GetKeys(group)
	if len(keys) > 0 {
		ctx = context.WithoutCancel(ctx)

		if err := db.GetCache().Removes(ctx, gconv.SliceAny(keys)); err != nil {
			g.Log().Errorf(ctx, "flush cache error, group: %s, keys: %v, %v", group, keys, err)
		} else {
			c.DeleteKeys(group, keys)
		}
	}
}

func (c *cacheInvalidator) Merge(invalidator *cacheInvalidator) {
	invalidator.rwMutex.RLock()
	defer invalidator.rwMutex.RUnlock()

	for group, keys := range invalidator.keys {
		for key := range keys {
			c.SetKey(group, key)
		}
	}
}

type cacheInvalidatorCtxKey struct{}

var invalidatorCtxKey = cacheInvalidatorCtxKey{}

func cacheInvalidatorFromCtx(ctx context.Context) (invalidator *cacheInvalidator) {
	if ctx != nil {
		invalidator, _ = ctx.Value(invalidatorCtxKey).(*cacheInvalidator)
	}

	return
}

func cacheInvalidate(ctx context.Context, db gdb.DB, table string, keys ...string) {
	set := gset.NewStrSet()
	for _, key := range keys {
		if key != "" {
			set.Add("SelectCache:" + cacheOption(db, table, key).Name)
		}
	}
	if set.Size() == 0 {
		return
	}

	group := db.GetGroup()
	keys = set.Slice()

	if gdb.TXFromCtx(ctx, group) != nil {
		if invalidator := cacheInvalidatorFromCtx(ctx); invalidator != nil {
			for _, key := range keys {
				invalidator.SetKey(group, key)
			}
		} else {
			g.Log().Errorf(ctx, "transaction context missing cache invalidator, group: %s, keys: %v", group, keys)
		}
		return
	}

	ctx = context.WithoutCancel(ctx)

	if err := db.GetCache().Removes(ctx, gconv.SliceAny(keys)); err != nil {
		g.Log().Errorf(ctx, "flush cache error, group: %s, keys: %v, %v", group, keys, err)
	}
}

func cacheHandler(db gdb.DB, table string, keys ...string) (handler gdb.HookHandler) {
	return gdb.HookHandler{
		Insert: func(ctx context.Context, input *gdb.HookInsertInput) (result sql.Result, err error) {
			defer func() {
				if err == nil {
					cacheInvalidate(ctx, db, table, keys...)
				}
			}()

			return input.Next(ctx)
		},
		Update: func(ctx context.Context, input *gdb.HookUpdateInput) (result sql.Result, err error) {
			defer func() {
				if err == nil {
					cacheInvalidate(ctx, db, table, keys...)
				}
			}()

			return input.Next(ctx)
		},
		Delete: func(ctx context.Context, input *gdb.HookDeleteInput) (result sql.Result, err error) {
			defer func() {
				if err == nil {
					cacheInvalidate(ctx, db, table, keys...)
				}
			}()

			return input.Next(ctx)
		},
	}
}

func cacheOption(db gdb.DB, table, key string, ttl ...time.Duration) (option gdb.CacheOption) {
	duration := time.Duration(0)
	if len(ttl) > 0 {
		duration = ttl[0]
	}

	if key != "" {
		key = ":" + key
	}

	return gdb.CacheOption{
		Duration: duration,
		Name:     db.GetGroup() + "@" + db.GetSchema() + "#" + table + key,
		Force:    true,
	}
}
