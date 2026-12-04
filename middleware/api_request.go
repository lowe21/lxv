package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"

	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/gogf/gf/v2/util/gconv"
	"github.com/gogf/gf/v2/util/gutil"

	"github.com/lowe21/lxv/common"
	"github.com/lowe21/lxv/pkg/errcode"
	"github.com/lowe21/lxv/pkg/jwt"
	"github.com/lowe21/lxv/pkg/validation"
)

type (
	AuthHandler func(ctx context.Context, token string, leeway bool) (*jwt.Payload, error)
	PermHandler func(ctx context.Context, payload *jwt.Payload, permission string, rootOnly bool) error
	PreHandler  func(ctx context.Context, req *common.APIReq) error
)

func APIRequest(authHandler AuthHandler, permHandler PermHandler, preHandler PreHandler) ghttp.HandlerFunc {
	return func(request *ghttp.Request) {
		err := request.GetError()
		if err != nil {
			request.Middleware.Next()
			return
		}
		defer func() {
			if exception := recover(); exception != nil {
				err = gerror.Newf("%v", exception)
			}
			request.SetError(err)
			request.Middleware.Next()
		}()

		handler := request.GetServeHandler()
		if handler == nil || !handler.Handler.Info.IsStrictRoute {
			return
		}

		if gconv.Bool(handler.GetMetaTag("notify")) {
			return
		}

		ctx := request.GetCtx()
		payload := &jwt.Payload{}

		auth := gconv.Bool(handler.GetMetaTag("auth"))
		if auth {
			authorization := request.Header.Get("Authorization")
			if authorization == "" {
				err = errcode.New(errcode.ErrUnauthorized, "Authorization header is empty")
				return
			}

			fields := gstr.Fields(authorization)
			if len(fields) != 2 || !gstr.Equal(fields[0], "Bearer") {
				err = errcode.New(errcode.ErrUnauthorized, "Authorization header is invalid")
				return
			}

			if authHandler == nil {
				err = errcode.New(errcode.ErrUnauthorized, "authHandler is nil")
				return
			}

			payload, err = authHandler(ctx, fields[1], gconv.Bool(handler.GetMetaTag("leeway")))
			if err != nil {
				return
			}
			if payload == nil {
				err = errcode.New(errcode.ErrUnauthorized, "payload is nil")
				return
			}
			if payload.SessionKey == "" {
				err = errcode.New(errcode.ErrUnauthorized, "sessionKey is empty")
				return
			}
		}

		req := &common.APIReq{}

		upload := gconv.Bool(handler.GetMetaTag("upload"))
		if !upload {
			params := request.GetRequestMap()
			if err = request.GetError(); err != nil {
				return
			}

			allowedParams := gconv.Map(req)
			for key := range params {
				if !gutil.MapContainsPossibleKey(allowedParams, key) {
					err = errcode.New(errcode.ErrInvalidParam, "business parameters must be placed within the `content`")
					return
				}
			}

			if err = validation.Validator(ctx, req, params); err != nil {
				err = errcode.New(errcode.ErrValidationFailed, err.Error())
				return
			}

			if auth {
				reqMap := gconv.MapStrStr(req)
				reqValues := make([]string, 0, len(reqMap))
				for _, key := range slices.Sorted(maps.Keys(reqMap)) {
					if key != "" && key != "sign" {
						reqValues = append(reqValues, key+"="+reqMap[key])
					}
				}
				hash := hmac.New(sha256.New, []byte(payload.SessionKey))
				if _, err = hash.Write([]byte(gstr.Join(reqValues, "&"))); err != nil {
					return
				}
				sign, decodeErr := hex.DecodeString(req.Sign)
				if decodeErr != nil || !hmac.Equal(hash.Sum(nil), sign) {
					err = errcode.ErrInvalidSign
					return
				}
			}
		}

		permission := handler.GetMetaTag("permission")
		rootOnly := gconv.Bool(handler.GetMetaTag("root-only"))
		if permission != "" || rootOnly {
			if !auth {
				err = errcode.New(errcode.ErrInternal, "when using permissions, meta `auth` must be set to true")
				return
			}
			if permHandler == nil {
				err = errcode.New(errcode.ErrInternal, "permHandler is nil")
				return
			}
			if err = permHandler(ctx, payload, permission, rootOnly); err != nil {
				return
			}
		}

		if !upload {
			if preHandler != nil {
				if err = preHandler(ctx, req); err != nil {
					return
				}
			}
			setParam(request, req.Content)
		}

		if auth {
			setParam(request, payload)
		}
	}
}

func setParam(request *ghttp.Request, data any) {
	dataMap := gconv.Map(data)
	for _, key := range slices.Sorted(maps.Keys(dataMap)) {
		if newKey := gstr.CaseCamelLower(key); newKey != key {
			if _, ok := dataMap[newKey]; !ok {
				dataMap[newKey] = dataMap[key]
			}
			delete(dataMap, key)
		}
	}
	request.SetParamMap(dataMap)
}
