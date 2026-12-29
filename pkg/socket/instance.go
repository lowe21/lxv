package socket

import (
	"context"
	"net/http"
	"slices"
	"sync"

	"github.com/gorilla/websocket"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

var (
	socket *Socket
	mutex  sync.Mutex
)

func instance() *Socket {
	mutex.Lock()
	defer mutex.Unlock()

	if socket == nil {
		options := defaultOptions()
		socket = &Socket{
			options: options,
			upgrader: websocket.Upgrader{
				CheckOrigin: func(request *http.Request) bool {
					if len(options.AllowedOrigins) > 0 {
						if slices.Contains(options.AllowedOrigins, "*") {
							return true
						}
						if origin := request.Header.Get("Origin"); origin != "" {
							return slices.Contains(options.AllowedOrigins, origin)
						}
					}
					return false
				},
			},
			redis: g.Redis(options.RedisGroup),
		}
		socket.register = &Register{
			Socket: socket,
		}
		socket.connector = &Connector{
			Socket:  socket,
			clients: make(map[string]map[string]*Client),
		}
		socket.broadcaster = &Broadcaster{
			Socket: socket,
		}
	}

	return socket
}

func Start() {
	instance().Start()
}

func Connect(request *ghttp.Request, clientID string, group ...string) error {
	return instance().Connect(request, clientID, group...)
}

func Notice(ctx context.Context, message []byte, clientIDs []string, group ...string) error {
	return instance().broadcaster.Notice(ctx, message, clientIDs, group...)
}

func Close(ctx context.Context, message []byte, clientIDs []string, group ...string) error {
	return instance().broadcaster.Close(ctx, message, "", clientIDs, nil, group...)
}

func OnConnect(callback ClientCallback) {
	instance().OnConnect(callback)
}

func OnClose(callback ClientCallback) {
	instance().OnClose(callback)
}

func Stop() {
	instance().Stop()
}
