package redsync

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/go-redsync/redsync/v4"

	"github.com/gogf/gf/v2/errors/gerror"
)

type RedMutex struct {
	options      *Options
	mutex        *redsync.Mutex
	locked       atomic.Bool
	extendCancel context.CancelFunc
}

func (r *RedMutex) Lock(ctx context.Context) (lockCtx context.Context, err error) {
	if r.locked.Load() {
		err = redsync.ErrFailed
		return
	}

	lockCtx = ctx
	lockCancel := context.CancelFunc(nil)

	if r.options.LockTimeout > 0 {
		lockCtx, lockCancel = context.WithTimeout(ctx, r.options.LockTimeout)
		defer lockCancel()
	}

	if err = r.mutex.LockContext(lockCtx); err == nil {
		r.locked.Store(true)
		lockCtx = r.extend(ctx)
	}

	return
}

func (r *RedMutex) TryLock(ctx context.Context) (lockCtx context.Context, err error) {
	if r.locked.Load() {
		err = redsync.ErrFailed
		return
	}

	if err = r.mutex.TryLockContext(ctx); err == nil {
		r.locked.Store(true)
		lockCtx = r.extend(ctx)
	}

	return
}

func (r *RedMutex) Unlock(ctx context.Context) (err error) {
	if r.extendCancel != nil {
		r.extendCancel()
		r.extendCancel = nil
	}

	unlockCtx, unlockCancel := context.WithTimeout(ctx, r.options.UnlockTimeout)
	defer func() {
		r.locked.Store(false)
		unlockCancel()
	}()

	if _, err = r.mutex.UnlockContext(unlockCtx); err != nil {
		if gerror.Is(err, redsync.ErrLockAlreadyExpired) {
			err = nil
		} else if _, ok := errors.AsType[*redsync.ErrTaken](err); ok {
			err = nil
		} else if _, ok = errors.AsType[*redsync.ErrNodeTaken](err); ok {
			err = nil
		}
	}

	return
}

func (r *RedMutex) extend(ctx context.Context) (extendCtx context.Context) {
	extendCtx, extendCancel := context.WithCancelCause(ctx)
	r.extendCancel = func() {
		extendCancel(context.Canceled)
	}

	go func() {
		ticker := time.NewTicker(r.options.Expiry / 3)
		defer func() {
			ticker.Stop()
			extendCancel(context.Canceled)
		}()

		for {
			select {
			case <-ticker.C:
				status, err := r.mutex.ExtendContext(extendCtx)
				if err != nil || !status {
					if extendCtx.Err() != nil {
						return
					}
					if err == nil {
						err = redsync.ErrExtendFailed
					}
					extendCancel(err)
					return
				}
			case <-extendCtx.Done():
				return
			}
		}
	}()

	return
}
