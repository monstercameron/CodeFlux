//go:build !js

package runmonitortransport

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/monstercameron/GoGRPCBridge/pkg/grpctunnel"
	"google.golang.org/grpc"
)

// NewBridge exposes the read-only service over the project's WebSocket gRPC
// tunnel with the same browser boundary as the product frontend.
func NewBridge(service *Service, launchSecret string) (http.Handler, error) {
	if service == nil {
		return nil, errors.New("run monitor service is nil")
	}
	if len(launchSecret) < 32 {
		return nil, errors.New("launch secret must contain at least 32 characters")
	}
	grpcServer := grpc.NewServer(grpc.MaxRecvMsgSize(maxMessageSize), grpc.MaxSendMsgSize(maxMessageSize))
	Register(grpcServer, service)
	return grpctunnel.Wrap(
		grpcServer,
		grpctunnel.WithOriginCheck(sameOrigin),
		grpctunnel.WithAuthorize(authorize(launchSecret)),
		grpctunnel.WithReadLimitBytes(maxMessageSize),
		grpctunnel.WithSessionMaxLifetime(30*time.Minute),
	), nil
}

func SessionCookie(secret string) *http.Cookie {
	return &http.Cookie{Name: SessionCookieName, Value: secret, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode}
}

func sameOrigin(request *http.Request) bool {
	origin, err := url.Parse(request.Header.Get("Origin"))
	if err != nil || origin.Scheme == "" || origin.Host == "" || origin.User != nil {
		return false
	}
	scheme := "http"
	if request.TLS != nil {
		scheme = "https"
	}
	return origin.Scheme == scheme && origin.Host == request.Host
}

func authorize(want string) func(*http.Request) error {
	return func(request *http.Request) error {
		cookie, err := request.Cookie(SessionCookieName)
		if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(want)) != 1 {
			return errors.New("invalid run monitor launch session")
		}
		return nil
	}
}
