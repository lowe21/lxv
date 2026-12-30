package socket

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"

	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/util/gconv"

	"github.com/lowe21/lxv/pkg/errcode"
	"github.com/lowe21/lxv/pkg/validation"
)

type ClientCallback func(ctx context.Context, client *Client)

type Client struct {
	*Socket
	conn      *websocket.Conn
	id        string
	token     string
	group     string
	input     chan []byte
	output    chan []byte
	done      chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	startOnce sync.Once
	closeOnce sync.Once
}

func (c *Client) ID() string {
	return c.id
}

func (c *Client) Token() string {
	return c.token
}

func (c *Client) Group() string {
	return c.group
}

func (c *Client) Start() {
	c.startOnce.Do(func() {
		c.wg.Go(c.writer)
		c.wg.Go(c.reader)
		c.wg.Go(c.handler)
	})
}

func (c *Client) Send(message []byte) {
	if c.isDone() {
		return
	}

	timer := time.NewTimer(c.options.WriteTimeout)
	defer timer.Stop()

	select {
	case c.output <- message:
	case <-c.done:
	case <-timer.C:
		g.Log().Errorf(c.ctx, "client send message timeout, clientID: %s, group: %s", c.id, c.group)
	}
}

func (c *Client) TrySend(message []byte) {
	if c.isDone() {
		return
	}

	select {
	case c.output <- message:
	case <-c.done:
	default:
		g.Log().Errorf(c.ctx, "client send message queue is full, clientID: %s, group: %s", c.id, c.group)
	}
}

func (c *Client) Close(message []byte) {
	c.closeOnce.Do(func() {
		if c.cancel != nil {
			c.cancel()
		}
		close(c.done)

		text := strings.ToValidUTF8(string(message), "")
		if len(text) > 123 {
			end := 123
			for !utf8.RuneStart(text[end]) {
				end--
			}
			text = text[:end]
		}

		if err := c.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, text), time.Now().Add(time.Second)); err != nil && !gerror.Is(err, websocket.ErrCloseSent) {
			g.Log().Errorf(c.ctx, "client close frame error, clientID: %s, group: %s, %v", c.id, c.group, err)
		}
		_ = c.conn.Close()
		if err := c.connector.DeleteClient(c); err != nil {
			g.Log().Errorf(c.ctx, "delete client error, %v", err)
		}
	})
}

func (c *Client) writer() {
	ticker := time.NewTicker(c.options.PingInterval)
	defer func() {
		ticker.Stop()
		c.Close(nil)
	}()

	for {
		select {
		case <-ticker.C:
			if c.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(c.options.WriteTimeout)) != nil {
				return
			}
		case message := <-c.output:
			if c.conn.SetWriteDeadline(time.Now().Add(c.options.WriteTimeout)) != nil {
				return
			}
			if c.conn.WriteMessage(websocket.TextMessage, message) != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *Client) reader() {
	defer c.Close(nil)

	c.conn.SetReadLimit(c.options.MessageMaxSize)
	if c.conn.SetReadDeadline(time.Now().Add(c.options.PongTimeout)) != nil {
		return
	}
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(c.options.PongTimeout))
	})

	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		select {
		case c.input <- message:
		case <-c.done:
			return
		}
	}
}

func (c *Client) handler() {
	defer func() {
		c.Close(nil)
		if callback := c.onClose.Load(); callback != nil {
			c.invokeCallback(context.WithoutCancel(c.ctx), *callback, "onClose")
		}
	}()
	if callback := c.onConnect.Load(); callback != nil {
		c.invokeCallback(c.ctx, *callback, "onConnect")
	}

	for {
		select {
		case message := <-c.input:
			if c.ctx.Err() != nil {
				return
			}

			input := &Input{}
			if err := gconv.Scan(message, input); err != nil {
				c.Send(Message(input.ID, input.Event, errcode.New(errcode.ErrInvalidParam, "message body should be a json object format")))
				continue
			}

			data, err := c.invokeEvent(c.ctx, input)
			if err != nil {
				c.Send(Message(input.ID, input.Event, err))
			} else {
				c.Send(Message(input.ID, input.Event, data))
			}
		case <-c.done:
			return
		}
	}
}

func (c *Client) invokeCallback(ctx context.Context, callback ClientCallback, event string) {
	if callback == nil {
		return
	}
	defer func() {
		if exception := recover(); exception != nil {
			g.Log().Errorf(ctx, "client %s callback panic, clientID: %s, group: %s, %+v", event, c.id, c.group, exception)
		}
	}()
	callback(ctx, c)
}

func (c *Client) invokeEvent(ctx context.Context, input *Input) (data any, err error) {
	defer func() {
		if exception := recover(); exception != nil {
			g.Log().Errorf(ctx, "event handler panic, %+v", exception)
			err = errcode.New(exception)
		} else if err != nil {
			g.Log().Error(ctx, gerror.Wrap(err,
				fmt.Sprintf("%s %s %v", input.ID, input.Event, input.Data)))
		}
	}()

	if err = validation.Validator(ctx, input, input); err != nil {
		return
	}

	event, err := GetEvent(input.Event)
	if err != nil {
		return
	}

	if err = ctx.Err(); err != nil {
		return
	}

	return event.Handler(ctx, input)
}

func (c *Client) isDone() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}
