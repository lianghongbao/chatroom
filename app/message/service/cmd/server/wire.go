//go:build wireinject
// +build wireinject

// build tag 保证这个 stub 不进最终产物（真正生效的是 wire_gen.go）。

package main

import (
	"log/slog"

	"chatroom/app/message/service/internal/biz"
	"chatroom/app/message/service/internal/conf"
	"chatroom/app/message/service/internal/data"
	obs "chatroom/app/message/service/internal/observability"
	"chatroom/app/message/service/internal/server"
	"chatroom/app/message/service/internal/service"
	"chatroom/app/message/service/internal/storage"
	"chatroom/pkg/middleware"
	"chatroom/pkg/nacos"
	pkgobs "chatroom/pkg/observability"

	"github.com/go-kratos/kratos/v3"
	"github.com/google/wire"
)

// wireApp 组装 kratos 应用。参数是配置段、registry 配置与 logger，返回 (kratos 应用, 清理函数, 错误)。
func wireApp(*conf.Bootstrap, *conf.Registry, *slog.Logger) (*kratos.App, func(), error) {
	panic(wire.Build(
		// 本域的 server 层：构造 HTTP/gRPC server 并注册 message 域的路由。
		server.ProviderSet,
		middleware.NewBlacklistChecker,
		data.ProviderSet,
		biz.ProviderSet,
		service.ProviderSet,
		// nacos：注册本实例 + 发现下游服务。
		nacos.NewNamingClient,
		nacos.NewRegistrar,
		nacos.NewDiscovery,
		// 把本服务的 registry.nacos 段翻译成 pkg/nacos.Options。
		conf.NacosOptions,
		// 把 *conf.Bootstrap 的子字段暴露为独立 provider。
		wire.FieldsOf(new(*conf.Bootstrap), "Server", "Data", "Auth", "Observability", "Storage", "MessageState"),
		// 观测能力：conf.Observability → observability.Config → *observability.Provider。
		obs.NewConfig,
		pkgobs.NewPromRegistry,
		pkgobs.New,
		// 对象存储：没配就返回 nil client，聊天图片上传能力自动关闭，
		// 不影响服务的其他功能。
		storage.NewClient,
		biz.NewStorageOptions,
		// server 中间件需要 middleware.TokenChecker（查 access token 黑名单）。
		wire.Bind(new(middleware.TokenChecker), new(*middleware.BlacklistChecker)),
		// 把 data.RemoteConversationClient 折成 biz 侧的几个窄接口。
		wire.Bind(new(biz.ConversationMembershipChecker), new(*data.MembershipAdapter)),
		wire.Bind(new(biz.UnreadCounter), new(*data.UnreadAdapter)),
		wire.Bind(new(biz.ConversationMemberLister), new(*data.MemberListerAdapter)),
		// 已读回执读写在 conversation 服务 —— 折成 biz 侧的窄接口。
		wire.Bind(new(biz.ReadReceiptRecorder), new(*data.ReadReceiptAdapter)),
		// 消息状态机的时间窗：conf.MessageState → biz.StateOptions。
		biz.NewStateOptions,
		// data.MessagePublisher 实现 biz.MessagePublisher。
		wire.Bind(new(biz.MessagePublisher), new(*data.MessagePublisher)),
		newApp,
	))
}
