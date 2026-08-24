package runmonitortransport

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	SnapshotMethodName = "/codeflux.runmonitor.v1.RunMonitor/GetSnapshot"
	SelectMethodName   = "/codeflux.runmonitor.v1.RunMonitor/SelectRun"
	FollowMethodName   = "/codeflux.runmonitor.v1.RunMonitor/SetFollowLatest"
	SessionCookieName  = "codeflux-runmonitor-launch"
	maxMessageSize     = 2 << 20
)

// Snapshot is the browser-safe, server-rendered monitor projection. HTML is
// already escaped by GoWebComponents; Styles contains the harvested rules for
// the same render pass.
type Snapshot struct {
	Revision uint64 `json:"revision"`
	HTML     string `json:"html"`
	Styles   string `json:"styles"`
}

// Service publishes immutable snapshots and serves only revisions newer than
// the caller has already applied.
type Service struct {
	mu       sync.RWMutex
	revision uint64
	payload  []byte
	html     string
	styles   string
	OnSelect func(context.Context, string) error
	OnFollow func(context.Context, bool) error
}

// SetFollowLatest changes the watcher's handoff policy. The boolean is session
// interaction state; the selected artifact and its lifecycle remain
// authoritative on the watcher side.
func (service *Service) SetFollowLatest(ctx context.Context, enabled *wrapperspb.BoolValue) (*emptypb.Empty, error) {
	if service.OnFollow == nil {
		return nil, status.Error(codes.Unimplemented, "follow-latest control is unavailable")
	}
	if err := service.OnFollow(ctx, enabled.GetValue()); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return &emptypb.Empty{}, nil
}

// SelectRun asks the watcher to resolve and load one retained artifact. The
// browser supplies an opaque directory identity, never a path.
func (service *Service) SelectRun(ctx context.Context, selected *wrapperspb.StringValue) (*emptypb.Empty, error) {
	if selected.GetValue() == "" {
		return nil, status.Error(codes.InvalidArgument, "retained run identity is required")
	}
	if service.OnSelect == nil {
		return nil, status.Error(codes.Unimplemented, "retained run selection is unavailable")
	}
	if err := service.OnSelect(ctx, selected.GetValue()); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return &emptypb.Empty{}, nil
}

func (service *Service) Publish(html, styles string) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	if service.revision > 0 && service.html == html && service.styles == styles {
		return nil
	}
	next := service.revision + 1
	payload, err := json.Marshal(Snapshot{Revision: next, HTML: html, Styles: styles})
	if err != nil {
		return err
	}
	if len(payload) > maxMessageSize {
		return errors.New("run monitor snapshot exceeds transport bound")
	}
	service.revision = next
	service.payload = payload
	service.html = html
	service.styles = styles
	return nil
}

func (service *Service) GetSnapshot(_ context.Context, after *wrapperspb.UInt64Value) (*wrapperspb.BytesValue, error) {
	service.mu.RLock()
	defer service.mu.RUnlock()
	if service.revision == 0 || after.GetValue() >= service.revision {
		return &wrapperspb.BytesValue{}, nil
	}
	return wrapperspb.Bytes(append([]byte(nil), service.payload...)), nil
}

type server interface {
	GetSnapshot(context.Context, *wrapperspb.UInt64Value) (*wrapperspb.BytesValue, error)
	SelectRun(context.Context, *wrapperspb.StringValue) (*emptypb.Empty, error)
	SetFollowLatest(context.Context, *wrapperspb.BoolValue) (*emptypb.Empty, error)
}

func Register(registrar grpc.ServiceRegistrar, implementation server) {
	registrar.RegisterService(&grpc.ServiceDesc{
		ServiceName: "codeflux.runmonitor.v1.RunMonitor",
		HandlerType: (*server)(nil),
		Methods: []grpc.MethodDesc{
			{MethodName: "GetSnapshot", Handler: getSnapshotHandler},
			{MethodName: "SelectRun", Handler: selectRunHandler},
			{MethodName: "SetFollowLatest", Handler: setFollowLatestHandler},
		},
	}, implementation)
}

func setFollowLatestHandler(srv any, ctx context.Context, decode func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	request := new(wrapperspb.BoolValue)
	if err := decode(request); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(server).SetFollowLatest(ctx, request)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: FollowMethodName}
	handler := func(ctx context.Context, request any) (any, error) {
		return srv.(server).SetFollowLatest(ctx, request.(*wrapperspb.BoolValue))
	}
	return interceptor(ctx, request, info, handler)
}

func getSnapshotHandler(srv any, ctx context.Context, decode func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	request := new(wrapperspb.UInt64Value)
	if err := decode(request); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(server).GetSnapshot(ctx, request)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: SnapshotMethodName}
	handler := func(ctx context.Context, request any) (any, error) {
		return srv.(server).GetSnapshot(ctx, request.(*wrapperspb.UInt64Value))
	}
	return interceptor(ctx, request, info, handler)
}

func selectRunHandler(srv any, ctx context.Context, decode func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	request := new(wrapperspb.StringValue)
	if err := decode(request); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(server).SelectRun(ctx, request)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: SelectMethodName}
	handler := func(ctx context.Context, request any) (any, error) {
		return srv.(server).SelectRun(ctx, request.(*wrapperspb.StringValue))
	}
	return interceptor(ctx, request, info, handler)
}
