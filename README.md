# chatroom

一个基于 Kratos v3 构建的即时通讯后端，按业务领域划分为五个独立服务。

| 服务 | 职责 | HTTP | gRPC |
|---|---|---|---|
| `chatroom-user` | 注册登录、token、用户资料、账号状态 | 8000 | 9000 |
| `chatroom-friend` | 好友申请 / 接受 / 拒绝 / 移除、好友列表 | 8001 | 9001 |
| `chatroom-conversation` | 单聊 / 群聊、成员增删、成员列表、群主转让 / 解散、未读数 | 8002 | 9002 |
| `chatroom-message` | 消息落库、历史分页、已读 / 未读 | 8003 | 9003 |
| `chatroom-ws-gateway` | WebSocket 长连接、在线状态、消息广播 | 8004 | — |

五个进程共用 MySQL、Redis、Nacos，端口经过错开设计，便于在本地同时启动。

## 快速开始

**1. 启动依赖**（MySQL + Redis + Nacos）：

```bash
docker compose -f deploy/docker-compose.yml up -d
docker compose -f deploy/docker-compose.yml down   # 停止
```

**2. 启动服务**。整仓为**单个** Go module，但每个服务需在**各自的目录**中启动：

```bash
make run-all       # 在仓库根执行，依次启动五个服务（后台）
make stop-all      # 停止全部服务
```

`run-all` 按依赖顺序依次拉起：`user` → `conversation` → `message` → `ws-gateway` → `friend`。
后续服务需通过 nacos discovery 调用前置服务，因此必须先启动被调用方。各服务之间
间隔 1 秒，确保 nacos 注册先行生效。

单独启动某个服务（前台运行，日志直接输出至终端）：

```bash
cd app/user/service && make run
```

`run-all` 启动的服务日志位于 `/tmp/chatroom-<服务>.log`。

**3. 验证**：

```bash
curl http://127.0.0.1:8000/healthz     # liveness，仅校验进程存活则返回 200
curl http://127.0.0.1:8000/readyz      # readiness，探测依赖，硬依赖故障时返回 503
```

工具链（wire / kratos CLI）：

```bash
go install github.com/google/wire/cmd/wire@latest
go install github.com/go-kratos/kratos/cmd/kratos/v3@latest
```

protoc 插件无需单独安装 —— `api/gen.sh` / `app/gen-conf.sh` 会将指定版本的
插件编译至 `.cache/protoc-plugins/`。

> **以 `go run` 手工启动时必须提供完整环境变量**，否则 nacos 鉴权失败，服务在启动
> 阶段即 panic（报错 `Code: 401, Message: User not found!` —— 此为 nacos 登录失败，
> 并非业务用户不存在）。
> `make run` 已内置这些变量；手工启动时可参考 `pkg/tools/dev-env.mk` 中的
> `COMMON_ENV`。
>
> 不要使用 `set -a; . pkg/tools/dev-env.mk` 导入环境变量 —— 该文件采用 Make 语法，
> `?=` 并非合法的 shell 语句，source 会静默失败，导致 `NACOS_USERNAME`/
> `NACOS_PASSWORD` 为空并触发 401 panic。如需手工导入，请逐个 `export`。

### 环境变量

下表列出本地开发所需的全部环境变量，默认值与 `configs/config.yaml` 中的占位符一致。

| 变量 | 默认值 | 说明 |
|---|---|---|
| `NACOS_SERVERS` | `127.0.0.1:8848` | 配置中心与注册中心地址 |
| `NACOS_NAMESPACE` | `3dbbf765-...` | 命名空间 id |
| `NACOS_USERNAME` / `NACOS_PASSWORD` | `nacos` / `123456` | nacos 账号 |
| `DB_SOURCE` | `root:123456@tcp(127.0.0.1:3306)/chat?...` | MySQL DSN |
| `REDIS_ADDR` | `127.0.0.1:6379` | Redis 地址 |
| `AUTH_JWT_SECRET` | dev 占位 | JWT 签名密钥 |
| `AUTH_INTERNAL_SECRET` | dev 占位 | 服务间内部调用凭证，**五个服务须保持一致** |
| `GATEWAY_HTTP_ADDR` | `0.0.0.0:8004` | 网关监听地址。多实例部署时须为每个实例分配不同端口 |
| `GATEWAY_INSTANCE_ID` | hostname | 网关实例 id。多实例部署时须错开，否则在线状态互相覆盖 |

## 架构概览

本节说明代码组织方式：分层模型、目录布局，以及服务之间的依赖关系。

### 技术栈

以下组合构成本项目的全部依赖面。

- **Kratos v3** —— 三层分层（service / biz / data）+ Wire 依赖注入
- **Protobuf** —— API 先行，契约定义于 `api/<域>/service/v1/`，生成 gRPC / HTTP / OpenAPI
- **ent v0.14.6** —— ORM，每个服务各持一份 schema（`app/<服务>/service/internal/data/ent/schema/`）
- **Redis** —— 缓存、限频、token 黑名单、Pub/Sub 广播、在线状态
- **Nacos 3.x** —— 服务注册发现与配置中心
- **JWT** —— 双 token（access / refresh），由中间件完成鉴权
- **gorilla/websocket** —— WebSocket 长连接

### 分层约定

三种模型形态贯穿三层：`biz` 持有 DO，`data` 持有 PO，`service` 仅负责 DTO ↔ DO 转换。

```
   client ──► DTO ──► service ──► DO ──► biz ──► DO ──► data ──► PO ──► storage
                                  ▲                ▲
                                  │ declares       │ implements
                                  └─── repo IF ────┘
```

| 层 | 持有 | 层间接口 | 禁止涉及 |
|---|---|---|---|
| service | — | DTO ↔ DO | PO、存储客户端 |
| biz | DO、usecase、repo 接口 | DO | DTO、PO、存储客户端 |
| data | PO、repo 实现 | DO ↔ PO | DTO |

- `service` 依赖**契约包**与 `biz`，**不依赖** `data`
- `biz` 仅为错误码枚举依赖**契约包**，**不依赖** `service` / `data`
- `data` 依赖 `biz` 以实现 repo 接口，**不依赖** `service`
- `cmd` 是唯一使用 Wire 组装三层的环节

新增资源时的实施顺序：定义 DTO → 建立 DO 与 repo 接口 → 实现 repo → Wire 接线并注册服务 → `make all`（在服务目录内执行）。

> 依赖方向的完整说明（「为何 service 不依赖 data」「跨域接口如何放置」）见
> [docs/architecture.md](docs/architecture.md)。

### 目录结构

整仓为**单个** Go module（`module chatroom`），仅有一个 `go.mod`，未使用 `replace`
与 `go.work`。目录划分参照官方 [go-kratos/beer-shop](https://github.com/go-kratos/beer-shop)
的思路：`api/` 存放契约，`app/` 存放微服务。

#### 三层视角

整棵目录树仅包含三个层级，阅读时先定位层级，再向下展开：

| 层 | 目录 | 内容 | 可被谁 import |
|---|---|---|---|
| ① 契约层 | `api/` | 仅含 proto 与生成的桩代码，**不含实现** | 所有服务 |
| ② 服务层 | `app/` | 可部署进程，三层分工位于 `internal/` 之下 | 仅可 import ① 与 ③ |
| ③ 共享层 | `pkg/` | 横切基础设施，所有服务保持一致 | 所有服务 |

`third_party/` 为 ① 的外部依赖，`docs/`、`deploy/` 为文档与运维产物，不参与编译。

#### ① 契约层 `api/`

每个业务域对应一个目录，目录名 = 域 = 服务名。契约与实现一一对应。

```
api/
├── gen.sh                       # 契约生成脚本（protoc，需从**仓库根**执行）
├── user/                        # 域 = 服务名
│   └── service/                 # chatroom/api/user/service/v1
│       ├── v1/
│       │   ├── user.proto       # 契约源码
│       │   ├── user.pb.go       # 生成产物（请勿手工修改）
│       │   ├── user_grpc.pb.go  # 生成产物（请勿手工修改）
│       │   ├── user_http.pb.go  # 生成产物（请勿手工修改）
│       │   └── error_reason.proto  # 该域的错误原因枚举
│       ├── openapi.yaml         # 生成产物
│       └── Makefile             # 契约级 target：api
├── friend/                      # 同上：friend/service/v1
├── conversation/                # 同上：conversation/service/v1
└── message/                     # 同上：message/service/v1
```

#### ② 服务层 `app/`

五个可部署服务。四个业务服务的结构完全一致，`ws-gateway` 为聚合网关。

```
app/
├── gen-conf.sh                  # 配置 proto 生成脚本（protoc，需从**仓库根**执行）
├── user/                        # 业务服务：user / friend / conversation / message
│   └── service/                 # chatroom/app/user/service
│       ├── cmd/
│       │   └── server/          # 进程入口
│       │       ├── main.go      # 读取 bootstrap → 建立 nacos → 装配 → 启动服务
│       │       ├── wire.go      # Wire 声明（依赖注入源头）
│       │       └── wire_gen.go  # Wire 生成产物（请勿手工修改）
│       ├── internal/            # 服务实现，三层分工
│       │   ├── conf/            # 配置契约
│       │   │   ├── conf.proto   # 本服务配置 proto（五个服务中文件名一致）
│       │   │   ├── conf.pb.go   # 生成产物
│       │   │   └── nacos.go     # 配置读取入口
│       │   ├── biz/             # 领域层：DO、usecase、repo 接口、typed error
│       │   ├── data/            # 数据层：repo 实现、存储客户端
│       │   │   ├── ent/         # ent schema —— 表结构的权威来源
│       │   │   ├── remote_<svc>.go          # 跨服务 gRPC 客户端：接口、构造函数、实现
│       │   │   ├── remote_<svc>_adapter.go  # 把该客户端适配成 biz 层的接口
│       │   │   └── health.go    # 依赖探测：硬依赖 / 软依赖判定
│       │   ├── service/         # 传输层适配：DTO ↔ DO，一个资源对应一个文件
│       │   ├── server/          # server 装配
│       │   │   ├── server.go    # ProviderSet、内部端点清单
│       │   │   ├── http.go      # NewHTTPServer
│       │   │   └── grpc.go      # NewGRPCServer
│       │   ├── observability/   # 观测配置转换层（conf → pkg/observability.Config）
│       │   └── storage/         # 对象存储抽象（仅 user / conversation / message）
│       ├── configs/
│       │   ├── bootstrap.yaml   # 引导配置：nacos 地址与 dataId
│       │   └── config.yaml      # 本服务业务配置（原样推送至 nacos）
│       ├── migrations/          # 建表 SQL（空库快照，表结构以 ent schema 为准）
│       ├── deploy/              # 本服务自带的 compose（仅 user）
│       ├── Dockerfile           # 构建上下文 = **仓库根目录**（依赖同仓 pkg/ 与 api/）
│       └── Makefile             # build / run / test / config / docker-build
├── friend/                      # 同上
├── conversation/                # 同上
├── message/                     # 同上
└── ws-gateway/                  # WebSocket 网关：连接池、心跳、协议编解码、广播
    └── service/
        ├── cmd/server/          # 同上
        ├── internal/
        │   ├── conf/            # 同上
        │   ├── data/            # 远端客户端 + 健康探测（无本地 DB）
        │   ├── gateway/         # 连接池 / 协议编解码 / 广播（本服务核心）
        │   ├── server/          # 同上
        │   └── observability/   # 同上
        └── configs/             # 同上
```

服务内 `internal/` 的依赖方向为单向：

```
service → biz → data        （server / cmd 仅负责装配）
```

`ws-gateway` 不包含 `internal/biz/` 与 `internal/service/`，也没有对应的
`api/` —— 它不对外暴露业务契约。

`migrations/` 仅四个业务服务具备（`ws-gateway` 不访问数据库）；`deploy/` 仅
`user` 与 `friend` 具备。

#### ③ 共享层 `pkg/`

横切关注点需在所有服务间保持一致，故统一置于 `pkg/`，由编译器保证其唯一性。

```
pkg/
├── nacos/         # Nacos client + 注册/发现 + 配置源
├── keys/          # Redis key / Pub-Sub 频道名（跨服务契约的权威来源）
├── errors/        # 框架级错误原因 COMMON_*（跨服务契约的权威来源）
├── health/        # 健康检查（liveness / readiness，跨服务统一语义）
├── middleware/    # JWT + 内部凭证 + 黑名单中间件
├── breaker/       # 跨服务 gRPC 调用的熔断器
├── limiter/       # Redis + Lua 令牌桶（业务限流）
├── dbpool/        # database/sql 连接池调优
├── observability/ # Metrics + tracing 中间件
├── oss/           # 对象存储抽象（签名 / 直传）
├── testutil/      # 测试辅助（DB / Redis / JWT）
└── tools/         # 构建辅助（dev-env.mk / nacos-config.sh），非 Go 代码
```

#### ④ 仓库根的其余部分

```
chatroom/
├── Makefile            # 仓库根编排：api / build / test / vet / config / proto / wire / all
├── go.mod              # module chatroom —— 整仓一份
├── go.sum
├── third_party/        # 第三方 proto 的唯一副本（全仓库一份）
│   └── google/api/     # annotations.proto + http.proto（离线依赖）
├── docs/               # 本 README 的展开文档
│   ├── architecture.md   # 分层与依赖方向的完整解释
│   ├── cross-service.md  # 跨服务契约与降级
│   ├── codegen.md        # 生成脚本与 protobuf 注册表
│   ├── ops.md            # 配置、健康检查、可观测性、本地环境、部署
│   ├── schema.md         # 表结构
│   └── ws-gateway.md     # 网关协议
├── deploy/             # 部署产物（CI 使用）
│   ├── deploy.sh
│   ├── docker-compose.yml
│   └── db/               # 建表 SQL
└── .github/
    └── workflows/
        └── deploy.yml    # CI：构建 + 推送镜像 + 部署
```

公共代码集中于 `pkg/` 的原因在于这些属于横切关注点，必须在所有服务间保持一致。
置于 `pkg/` 后，一致性由编译器保证。`pkg` 不依赖任何服务，依赖方向为单向：
服务 → pkg。

### 依赖的是契约，不是服务

跨服务调用仅 import 对方的**契约包**（`api/<域>/service/v1`），不 import 对方的
`internal/`。契约单独置于 `api/`，因此 user 服务更换 ORM、拆分表结构或调整内部
实现时，friend 的代码无需任何改动。

依赖方向恒为**服务 → 契约 → 无**：

- `pkg` 不反向依赖任何服务。
- 契约之间**互不依赖**（各域的 proto 不 import 其他域的 proto）。

单 module 意味着上述依赖属于**同一仓库内的 import path**，无需 `replace`，
本地修改契约后立即生效。若将某个域拆分为独立仓库，只需将 `api/<域>` 抽取为独立的
module 并调整版本号 —— import 路径与依赖箭头保持不变。

每个进程仅注册自身域的路由。`chatroom-user` 在 :8000 响应 `/api/user/*`，
对 `/api/friend/*` 返回 404。跨服务端点（如 user 的 `GetFriendProfiles`）
经由 `X-Internal-Token` 内部凭证访问，并在 `internal/server` 的 `InternalOps` 中登记。

## 核心约定

本节为跨服务、跨文件必须保持一致的约定 —— 违反它们不会触发编译错误，只会在运行时静默失效。

### 用户标识（uid）

用户标识采用**字符串 UUIDv7**，而非自增整数。

```
01a19d58-f992-7ca9-807e-dc1cb20c5ef7
```

- **定宽 36 字符**，DB 列类型为 `CHAR(36)`。
- **UUIDv7**：前 48 位为毫秒时间戳，字符串字典序即生成时间序。代码中需要一致全序的
  位置（单聊 `pair_key` 归一化、成员列表排序）直接按字符串排序。
- **不可枚举**：自增 id 可被遍历，uid 不具备该风险。
- **不透明**：客户端不解析、不依赖其结构。

JWT 的 `sub` claim 存储的即为 uid 字符串。

> **uid ≠ 记录主键。** `users.id` 为 uid（字符串），但 `friends.id`、`conversations.id`、
> `messages.id` 仍为自增整数 —— 那属于记录标识，仅在本服务内部使用，不跨服务传递。
> 跨服务传递的始终是 uid。

「不存在」的哨兵值为空串 `""`，而非 `0`。

### 认证与内部凭证

对外接口采用 JWT，服务间调用使用另一套内部凭证 —— 两套校验完全分离。

**对外接口**使用 JWT。access token 有效期 15 分钟，refresh token 有效期 7 天；
refresh token 在 Redis 中按 jti 存储，注销即刻删除；access token 的 jti 进入
黑名单（`chatroom:token:bl:`），用于登出后的吊销。

**仅供服务间调用**的端点使用内部凭证 `X-Internal-Token`，与 JWT 校验相互独立：

| 端点 | 调用方 | 用途 |
|---|---|---|
| `/api.user.v1.User/GetFriendProfiles` | friend | 拉取好友昵称 / 头像 |
| `/api.user.v1.User/GetConversationMemberProfiles` | conversation | 拉取会话成员昵称 / 头像 |
| `/api.conversation.v1.Conversation/CheckMembership` | message | 发送消息前确认调用方是否在会话中 |
| `/api.conversation.v1.Conversation/UpdateUnread` | message | 增减会话级未读数 |
| `/api.conversation.v1.Conversation/UpdateUnreadBatch` | message | 批量增减会话级未读数 |
| `/api.conversation.v1.Conversation/GetUnread` | message | 查询会话级未读数 |
| `/api.conversation.v1.Conversation/ClearUnread` | message | 清零会话级未读数（原子操作） |
| `/api.conversation.v1.Conversation/ListUnread` | message | 查询所有会话的未读数（角标） |
| `/api.conversation.v1.Conversation/ListConversationMembers` | ws-gateway | 计算广播目标（网关无用户身份） |
| `/api.conversation.v1.Conversation/ListUserConversations` | ws-gateway | 用户上下线时定位其所属会话，以便通知同伴 |
| `/api.conversation.v1.Conversation/MarkMessagesRead` | message | 记录已读回执（回执存在 conversation 服务） |
| `/api.conversation.v1.Conversation/ListReadReceipts` | message | 列读了某条消息的成员 |
| `/api.conversation.v1.Conversation/ListReadMessageIDs` | message | 列某成员读过的消息 id（锚点） |

前两个 user 端点均跳过 `is_visible_to_stranger` 判定 —— 同会话成员与已添加好友之间
应互相可见，陌生人可见性防护不应构成阻碍。

### HTTP 响应格式

失败响应统一为 Kratos v3 内置的 `errors.Error` —— 由框架自带的
`DefaultErrorEncoder` 输出，仓库内没有自定义 error encoder：

```json
{"code": 401, "reason": "USER_BAD_CREDENTIALS", "message": "invalid username or password"}
```

`reason` 是**机器可读的跨服务契约**，前端按它分支；`message` 仅供展示，不保证稳定。

成功响应**没有包装层** —— handler 返回的 proto message 直接被 marshal 成响应体：

```json
{"conversations": [{"id": 1, "type": 1, "member_count": 2}]}
```

判断成功看 HTTP 状态码，不依赖 body。gRPC 侧同理 —— 契约包里定义的 Reply message
即为完整响应。

各域的 `openapi.yaml` 里只有 200 响应 —— 错误响应不在 OpenAPI 契约里。整条
Kratos v3 工具链都没有表达「某个端点会以 4xx 失败」的地方：`protoc-gen-openapi`
只声明成功响应，`google.api.http` 注解也没有描述错误响应的字段。

所以错误的契约在文档里，不在 openapi.yaml 里。完整的错误码清单见
[docs/errors.md](docs/errors.md) —— 那里还标明了每个 reason 出现在哪些端点、
返回什么状态码。

### 跨服务契约

部分值属于两个服务之间的契约 —— 双方必须计算出完全一致的字符串，复制两份字面量
将导致静默故障。此类值统一置于 **`chatroom/pkg/keys`**（唯一一份）：

- `MessageChannel(convID)` / `MessageChannelPattern()` —— 消息广播的 Pub/Sub 频道名
- `MemberInvalidatedChannel()` —— 会话成员变更通知频道
- `TokenBlacklistKey(jti)` —— access token 黑名单
- `RefreshTokenKey(jti)` —— refresh token 存储位置

跨域错误原因分为两处：域特有的保留在 `api/<域>/service/v1/error_reason.proto`，
框架级的（未认证、上游不可用……）为 **`chatroom/pkg/errors`** 中的纯 Go 枚举
（`COMMON_*`）—— 之所以只有一份，是因为 reason 字符串同样属于跨服务契约。

域特有的原因保留在各自的 proto 中，例如「token 被拉黑」使用 user 域的
`USER_TOKEN_BLACKLISTED`。各服务在自身 `internal/server` 中通过
`middleware.WithBlacklistedReason(...)` 传入原因
（`pkg/middleware` 不感知任何服务的 proto）。

### 降级与熔断

跨服务调用无法取得结果时**必须返回 error，不得返回空列表 / 空切片**。
部分接口以「请求发出但无响应」判定「用户不存在」，返回空值会被误判。

| 场景 | 返回 | 上层行为 |
|---|---|---|
| user 服务不可达 / 未配置 `internal_secret` | error | 存在性校验**放行** |
| user 服务可达，用户确实不存在 | missing 列表 | 拒绝，返回 `CONVERSATION_USER_NOT_FOUND` |
| 批量拉取资料时某一片失败 | 整体 error | 仅记录 warn，列表主体照常返回 |

user 服务的批量端点单次最多接收 **200 个 id**，超出部分静默截断。调用方必须
自行分片（`remote_user.go` 中的 `batchProfiles`），否则被截断的 id 会被误判为「不存在」。

下游宕机或响应变慢时，熔断器直接拒绝请求，使其快速失败，上层降级逻辑随即生效。
实现全部位于 **`chatroom/pkg/breaker`**，接在跨服务 gRPC 客户端中间件链的**最内层**：

```go
grpc.WithMiddleware(
    authForwarding(),      // 用户 JWT 透传
    internalForwarding(),  // 内部凭证
    oteltrace.Client(),    // trace
    breaker.Client(),      // 熔断 —— 置于最内层
)
```

置于最内层的原因：被熔断拒绝的请求仍可经过 tracing，因而 trace 中能够记录此次拒绝。

默认参数：

| 参数 | 默认 | 说明 |
|---|---|---|
| `failureRatio` | 0.5 | 窗口内失败率超过该值即触发熔断 |
| `request` | 20 | 窗口内至少累积该数量请求才进行评估 |
| `window` | 10s | 滚动统计窗口（桶宽 1s） |
| `openDuration` | 30s | 熔断打开后进入半开状态试探的等待时长 |
| `halfOpenMax` | 1 | 半开状态下放行的试探请求数 |

仅 5xx（500 / 503 / 504）计为失败：下游返回 404「用户不存在」属于业务结果。
熔断拒绝时上层获得的是 **error**，而非空结果。

> 完整的降级契约、熔断参数设定依据、内部凭证清单及跨服务实践问题见
> [docs/cross-service.md](docs/cross-service.md)。

## 各服务要点

本节说明各服务自身的业务规则 —— 仅阅读代码难以推断的部分。

### 会话服务的群管理规则

以下若干规则无法从代码直接推断：

- **单聊不支持退群**。单聊仅有两个成员，退群会导致另一方落单，接口直接返回
  `CONVERSATION_NOT_GROUP`。单聊亦无群主，因而没有转让 / 解散能力。
- **群主不能退群**，须先转让群主（`TransferOwner`）或解散（`DissolveConversation`）。
  新群主必须为群成员，否则返回 `CONVERSATION_NOT_FOUND`（不泄露会话是否存在）。
- **非成员访问群详情按「不存在」处理**（`CONVERSATION_NOT_FOUND`），避免被探测出
  「该会话存在但当前用户不在线」。仅列成员（`ListMembers`）返回 `CONVERSATION_NOT_MEMBER`。
- **添加成员时校验用户真实存在**，不存在的 uid 返回 `CONVERSATION_USER_NOT_FOUND` ——
  否则会残留永缺昵称与头像的无效成员。user 服务不可达时放行（降级为查库）。
- **成员上限**由 `biz.MaxGroupMembers` 控制，biz 层与 repo 层各设一道校验。

### 群头像

群头像与个人头像为两套独立机制，但共用 `pkg/oss` 的同一份上传抽象。

| | 个人头像 | 群头像 |
|---|---|---|
| 签约服务 | user | conversation（自行签发，不经由 user） |
| object 前缀 | `avatar/<uid>/` | `group_avatar/<会话ID>/` |
| 修改权限 | 本人 | 仅群主 |
| 存储列 | `users.avatar` | `conversations.avatar` |

流程与个人头像一致，采用 PostObject 直传 —— 图片字节不经过自身服务器：

1. 客户端调用 `GetGroupAvatarUploadToken`（`POST /api/conversation/avatar/upload_token`）
   获取凭证。签发前校验「会话为群聊且调用方为群主」。
2. 客户端将 `fields` 原样填入 FormData，文件置于**最后一个**域，POST 至 `host`。
3. 客户端将返回的 `public_url` 填入 `UpdateConversation` 的 `avatar` 字段。

服务端不接触文件字节，但需校验三道关卡 —— 均位于 `pkg/oss.Uploader.ValidateURL`：

- **host / 目录前缀 / 后缀**须在白名单内。前缀锁定为 `group_avatar/<会话ID>/`，
  客户端即便持有临时凭证也无法写入其他群目录。
- **对象必须真实存在**，且大小与 MIME 类型符合 policy —— 仅校验格式的话，
  外部链接即可将群头像指向任意位置。
- **后缀白名单 fail closed**：未配置白名单即「不允许任何后缀」，而非「允许全部」。

`UpdateConversation` 的 `name` 与 `avatar` 同时留空表示无操作，返回
`CONVERSATION_INVALID_ARGUMENT`。留空代表「不修改」，因此修改头像时传入空串作为名称即可。

### 上传对象的缓存策略

个人头像、群头像、聊天图片、聊天视频四类上传均采用同一套 PostObject 直传，
**都会为对象附带 `Cache-Control: public, max-age=31536000, immutable`**。

之所以敢声明 immutable，是因为 object key 每次上传均为新值（`pkg/oss` 中的 `newObjectID`），
**同一地址永远对应同一份内容**。若不设置该响应头，OSS 不会返回 `Cache-Control`，
缓存策略交由浏览器自行决定，实际效果是每次访问均回源校验。

该字段**必须同时出现在 policy 的 conditions 与表单域中**，OSS 两侧都会校验：

- policy 中存在、表单域中缺失 → 拒绝（`InvalidArgument`）
- 表单域中存在、policy 中缺失 → 同样拒绝

两侧均由 `pkg/oss.PostUploadForm` 生成（`GeneratePostUploadForm` 写入 policy，
`Fields()` 输出表单域），**请勿在其他位置自行拼装字段清单** —— 缺少任一字段
都会导致上传失败，且报错信息与 Cache-Control 无关，排查成本较高。

客户端需原样提交 `fields`（chatroom-web 的做法是将整个 FormData 复制过去）。
注意：**旧版客户端若丢弃不识别的字段，上传将失败** —— policy 要求该字段必须存在。

### 消息服务的规则

消息是本项目中最为复杂的域，以下若干规则无法从代码直接推断。

- **历史消息采用游标分页，不使用 OFFSET**。游标为「上一页最后一条消息的 id」，
  下一条查询 `id < cursor`。复合索引 `(conversation_id, id)` 同时覆盖过滤与排序，无需回表。
- **「加载更旧」与「加载更新」是两个方向，需要两个端点**。
  `ListMessages`（`/api/message/list`）以**倒序**翻阅历史，游标语义为「比该 id 更旧的」；
  断线重连补消息需要「比该 id 更新的」，方向相反，因此单独提供
  `ListMessagesSince`（`/api/message/since`），按 id **正序**返回。网关的 `resume` 帧走该端点。
- **发送消息需校验成员身份**，下游不可达时**拒绝**而非放行。成员校验能力缺失
  （接线配置错误）同样拒绝 —— 放行等同于消息服务完全不做鉴权。
- **消息内容存储为 TEXT，而非 VARCHAR**。ent 的 `field.String` 未指定 `MaxLen` 时默认映射为
  `varchar(255)`，85 字的中文消息无法容纳。须显式声明
  `SchemaType(map[string]string{"mysql": "text"})`。
- **未读数存储于 conversation 服务的成员表**（`conversation_members.unread_count`），
  message 服务经由内部凭证增减。
- **发送消息后为除发送方外的所有成员新增一条未读**。未读数更新失败仅记录日志，不影响发消息结果。
- **未读数清零走独立的 `ClearUnread` 端点**，服务端通过单条 UPDATE 完成清零。
  不应让调用方「先 GetUnread 再 UpdateUnread(-n)」—— 两步之间存在窗口，
  并发到达的新消息会被吞掉。
- **未读数下游不可达时返回 503**，而非 500。
- **查询单个会话的未读数同样需先验证成员身份**，否则可篡改 `conversation_id` 探测他人会话。
- **消息内容上限**为 `biz.MaxMessageContentLen`（按 rune 计数，非字节）。
- **图片与视频走同一条直传链路**，各自具备一套策略：
  - 目录前缀不同（`chat_image/<uid>/` 与 `chat_video/<uid>/`）——
    **必须分开**，否则签发图片凭证时留下的 key 能被视频策略校验通过，反之亦然。
  - 后缀白名单与大小上限不同，均从配置读取（`image_max_size` / `video_max_size`）。
    视频默认 5MB，调整配置即生效，无需改动代码。
  - 上限**由 OSS 服务端强制**：写入 PostObject policy 的 `content-length-range`，
    超限的直传会被直接拒绝（`EntityTooLarge`），文件不落盘。前端的上传前校验仅用于
    避免一次注定失败的直传，并非强制的唯一保障。
  - 视频消息的 `content` 存储视频 URL（与图片一致存储 URL），后端会校验该地址
    确由本服务签发、对象真实存在、大小与类型符合策略 —— 外部链接将被拒绝。

### 消息状态机

消息发出之后还能**撤回**、**编辑**、标记**已读回执**。规则见
[docs/message-state.md](docs/message-state.md)，这里只列无法从代码直接推断的几条。

- **撤回与编辑都只对发送者本人开放**，且只在发送后的**时间窗**内（默认 2 分钟，
  可配置）。窗口从**发送时间**算，不是从「第一次尝试撤回」算 ——
  后者会让反复失败重试无限延长窗口，等于没有窗口。
- **撤回是幂等的**：撤回过的消息再撤一次返回已撤回状态而不是报错。
  客户端网络抖动时会重试，报错会让用户以为撤回失败了。
- **只有文本消息能编辑**。图片 / 表情 / 视频的 `content` 是 URL 或表情字符，
  改了也对不上上传时签发的凭证校验 —— 要换内容直接重发一条。
- **状态变更走同一个 `message` 帧广播**，不新开 revoke / edit 帧类型。
  客户端按 `message_id` 找到本地那条消息改状态。多一套帧类型会让客户端多一套分支，
  消息列表里还容易漏处理。
- **已读回执存在 conversation 服务，不在 message 服务**。「谁读了」是
  **会话成员关系**，不是消息属性 —— 一条消息可能被多个人读，消息本身表达不了。
  回执服务跨进程调用（`X-Internal-Token`），message 服务是调用方。
- **回执存的是锚点不是逐条记录**：「某成员读到了第 N 条」。数据量从
  O(消息数 × 成员数) 降到 O(成员数)。message 服务才知道「消息 id → 真实存在」
  的映射（id 是全局自增主键，不连续），所以由它按 id ≤ 锚点过滤。

### WebSocket 网关

网关为**无状态**组件：不落库，仅维护连接与转发。端点为 `ws://host:8004/ws?token={JWT}`。
token 置于 query 而非 header —— 浏览器的 WebSocket API 不支持自定义 header。

上行 / 下行帧的完整 JSON 见 [docs/ws-gateway.md](docs/ws-gateway.md#协议)，
此处仅列出最常用的三种帧：

| 帧 | 方向 | 语义 |
|---|---|---|
| `chat` | 上行 | 发送消息。网关转发至 message 服务落库，成功后返回 `ack` |
| `status` | 上行 | 查询在线状态。携带 `user_id` 查询单人，携带 `conversation_id` 查询整个会话（返回 `presence` 帧） |
| `resume` | 上行 | 断线重连补消息。携带 `last_message_id`，网关调用 `ListMessagesSince` 按**正序**补回 |

消息本身**不**通过发送方那条连接回推 —— 而是由 Redis Pub/Sub 广播返回，
所有连接（含发送方自身的其它端）均会收到，路径保持统一：

```
客户端A ──ws──► ws-gateway ──gRPC──► message 服务 ──► MySQL 落库
                    ▲                                    │
                    │                                    ▼
              Redis Pub/Sub ◄─── chatroom:msg:{convId} ─┘
                    │
                    └──► 目标成员在本实例上的连接 ──► 客户端B
```

在线状态存储于 Redis，因此**跨实例可见**。多实例部署时**端口与实例 id 均须错开**
（`GATEWAY_HTTP_ADDR` / `GATEWAY_INSTANCE_ID`），否则在线状态互相覆盖。

网关是**唯一缺乏业务鉴权兜底的入口**，握手上设置了三道关卡（先限流再验 token）：

| 关卡 | 环境变量 | 默认 | 拒绝时返回 |
|---|---|---|---|
| 单 IP 握手限流（令牌桶） | `GATEWAY_HANDSHAKE_RATE` / `GATEWAY_HANDSHAKE_BURST` | 20 次/秒，突发 40 | **429** |
| 本实例连接数上限 | `GATEWAY_MAX_CONNECTIONS` | 5000 | **503** |
| 单用户连接数上限 | `GATEWAY_MAX_CONNS_PER_USER` | 5 | **429** |

> 协议帧全表、消息流转细节、多实例部署、准入限制及相关规则见
> [docs/ws-gateway.md](docs/ws-gateway.md)。

### 限流

限流分为两类，机制不同，不应混用：

| 类型 | 机制 | 状态存储位置 | 适用范围 |
|---|---|---|---|
| **业务限流** | Redis + Lua 令牌桶 | Redis（全集群共享） | 登录失败锁定、注册、好友操作 |
| **准入限流** | 内存令牌桶 | 进程内存 | WS 握手、连接数配额 |

两者均采用**令牌桶**：桶容量为 `capacity`，每秒补充 `rate` 个令牌。
通过 Lua 脚本执行「读取余量 → 扣减 → 写回」，由 Redis 单线程保证原子性。

业务限流在 **biz 层显式调用**，而非置于中间件层 —— 限流维度为「调用方身份」
（用户名 + IP、caller uid），而非「端点」。

| 场景 | 维度 | 默认参数 | 超限返回 |
|---|---|---|---|
| 登录失败 | 用户名 + IP | 容量 5 次，15 分钟回充满 | `USER_LOGIN_LOCKED` (429) |
| 注册 | IP | 容量 10，速率 5 个/分钟 | `USER_RATE_LIMITED` (429) |
| 用户名校验 | IP | 容量 60，速率 2 个/秒 | `USER_RATE_LIMITED` (429) |
| 好友申请 | 调用方 uid | 容量 30，速率 30 次/分钟 | `FRIEND_RATE_LIMITED` (429) |
| 好友同意/拒绝 | 调用方 uid | 容量 60，速率 60 次/分钟 | `FRIEND_RATE_LIMITED` (429) |
| 删除好友 | 调用方 uid | 容量 30，速率 30 次/分钟 | `FRIEND_RATE_LIMITED` (429) |

参数在 `configs/config.yaml` 的 `rate_limit` / `rate_limits` 段中调整。

Redis 不可达时**放行**而非拒绝。唯一例外是 ws-gateway 的连接数配额 ——
配额存放于内存，Redis 故障时依然生效。

## 配置与运维

配置按 **file < nacos < env** 合并，每个服务读取**两个**文件：`bootstrap.yaml`
（指定连接的 nacos，**不进入** nacos）与 `config.yaml`（业务参数，**进入** nacos）。
拆分的目的是切断循环依赖 —— nacos 上会存有自身地址的一份副本，该陈旧副本会静默
覆盖本地刚修改的新值。

nacos 上修改配置**不会热更新** —— 服务仅在启动时读取一次配置，修改后须重启。

| 端点 | 语义 | 探测内容 | 失败后果 |
|---|---|---|---|
| `/healthz` | **liveness** | 仅判断进程存活，**不访问任何依赖** | 依赖故障时**不得**失败：重启 pod 无法解决 MySQL 宕机 |
| `/readyz` | **readiness** | 探测关键依赖 | 硬依赖故障时返回 **503**，K8s 将该 pod 从 endpoint 中摘除 |

硬软依赖的判定依据只有一个：**该依赖故障后，服务能否正确处理请求**。
MySQL 对四个业务服务为硬依赖，Redis 为软依赖；Redis 对 ws-gateway 为硬依赖
（Pub/Sub 是消息投递至客户端的唯一通道）。

数据库连接池的默认值在生产环境中并不安全，各服务均显式配置了 `max_open_conns` /
`max_idle_conns` / `conn_max_lifetime` / `conn_max_idle_time`（兜底逻辑位于 `pkg/dbpool`）。
⚠️ 连接额度为**所有服务共享**：5 服务 × 10 副本 × 10 连接 = 500 条，
MySQL 的 `max_connections` 需配置得更大（默认值 151 不足）。

metrics 与 trace **默认关闭**，通过 `METRICS_ADDR` / `OTEL_EXPORTER_OTLP_ENDPOINT` 开启；
空值表示「关闭」，而非「使用默认地址」（本地五个服务同时启动会发生端口冲突）。

> 配置加载顺序、环境变量全表、探针配置、可观测性细节、连接池参数与部署流程见
> [docs/ops.md](docs/ops.md)。生产部署手册见 [deploy/README.md](deploy/README.md)。

## 开发指南

本节为日常代码改动所遵循的流程 —— 变更表结构、生成代码、执行测试。

### 表结构变更

**权威来源为 ent schema**（每个服务各持一份，位于 `app/<服务>/service/internal/data/ent/schema/`）。
修改 schema 后重启对应服务，ent 会比对当前状态，仅执行必要的 `ALTER TABLE` 将库表对齐至 schema。

```bash
vim app/<服务>/service/internal/data/ent/schema/xxx.go
make -C app/<服务>/service run   # 重启即生效
```

注意：**ent 不会删除列** —— 废弃的列须手工执行 `ALTER TABLE ... DROP COLUMN`。
**不建立外键约束**，引用完整性由应用层保证。

> 多副本下的并发 DDL（auto-migrate 由每个进程在启动时各自执行）、单聊唯一性、
> `migrations/*.sql` 的定位，见 [docs/schema.md](docs/schema.md)。

### 代码生成

`*.pb.go`、`*_grpc.pb.go`、`*_http.pb.go`、`wire_gen.go` 均为生成产物，**请勿手工修改**。

```bash
# 契约：生成 grpc / http stub 与 openapi.yaml
cd api/user/service && make api

# 配置 + Wire（在服务目录中执行）
cd app/user/service && make all
```

仓库根聚合全部服务与契约：

```bash
make api     # 重新生成四个契约包
make config  # 生成五个服务的 conf proto
make proto   # 契约 + 各服务的 conf proto
make all     # 契约 + conf proto + Wire + go mod tidy
make build   # 构建五个服务
make test    # 运行五个服务的单元测试
```

> 生成脚本的 proto_path 约定与 kratos CLI 生成 service 骨架的用法，见
> [docs/codegen.md](docs/codegen.md)。

### 测试

采用分层测试：service 层以 fake repo 为基础并在 fake 之上构建真实 usecase，
biz 层以 fake repo 为基础，data 层直接对接真实存储。gateway 包的测试启动真实的
`httptest` 服务器与真实 WebSocket 客户端，Redis 相关用例（订阅 / 在线状态）在
`CHATROOM_TEST_REDIS_ADDR` 不可达时跳过。

集成测试为每个用例创建临时库 `chatroom_test_<纳秒>`，运行结束后自动 DROP，
不触碰共享的 `test` 库。底层依赖 `CHATROOM_TEST_ROOT_DSN` 环境变量，
未设置时这些用例会跳过。

公共测试辅助位于 `chatroom/pkg/testutil/`（各服务共用一份）：

| 辅助 | 作用 |
|---|---|
| `testutil.NewDB(t)` | 创建名称唯一的临时库，运行调用方的 `Migrate`，结束时 DROP |
| `testutil.NewRedis(t)` | 连接 DB 15 的客户端，不可达时跳过 |
| `testutil.AuthedCtx(t, uid)` | 携带有效 JWT 的 context |

各域的 data 层测试位于自身的 `app/<域>/service/internal/data/` 之下，
以该域的 `newTestDB(t)`（见 `testsupport_test.go`）封装 `testutil.NewDB`。

跨域用例（如拉取 user 服务的资料）置于**调用方**域的 data 包中，
将 gRPC client 替换为内存替身 —— 跳过传输层，但走的仍是生产 adapter 路径。

> **Redis Pub/Sub 不按 DB 隔离** —— DB 14 上的订阅同样能接收到 DB 15 发布的消息。
> Pub/Sub 的测试隔离依赖**频道名**，而非切换 DB。

> **gorilla/websocket 的读超时不可恢复**。一旦 `SetReadDeadline` 到期，
> 连接即永久失效 —— 后续 `ReadMessage` 立即返回同一超时错误，重设更长的
> deadline 亦无济于事。因此客户端**不应**采用「设置短超时读取一帧」的方式等待新帧，
> 那会毒化连接。
>
> 正确做法是「每条连接配一个后台读协程 + channel」—— 读取阻塞在 channel 上，
> 无需 deadline，超时亦不影响连接。心跳通过 pong 实现。

### 常用命令

每个服务在各自的目录中执行：

```bash
cd app/user/service
make build             # 编译至 app/user/service/bin/chatroom-user
make vet
make test              # 单元测试，不依赖外部组件
make test-integration  # data 层 repo + 跨域链路，需要 MySQL
make clean
```

五个服务与公共 module 全部执行一遍（仓库根）：

```bash
make build
make test
```

## 文档索引

| 文档 | 内容 |
|---|---|
| [CLAUDE.md](CLAUDE.md) | 分层契约与跨服务语义 —— **修改模板前必读** |
| [docs/architecture.md](docs/architecture.md) | 分层约定的完整解释、依赖方向、目录结构详解、Protobuf 注册表 |
| [docs/cross-service.md](docs/cross-service.md) | 跨服务调用、契约、降级、熔断、Redis key、实践问题 |
| [docs/errors.md](docs/errors.md) | 错误码总表：reason → HTTP 状态码、响应结构、契约约束 |
| [docs/ws-gateway.md](docs/ws-gateway.md) | WebSocket 网关协议帧全表、消息流转、多实例、准入限制 |
| [docs/message-state.md](docs/message-state.md) | 消息状态机：撤回 / 编辑 / 已读回执、时间窗、广播语义 |
| [docs/schema.md](docs/schema.md) | 表结构变更、ent auto-migrate、并发 DDL、单聊唯一性 |
| [docs/codegen.md](docs/codegen.md) | 代码生成约定、protoc proto_path、kratos CLI |
| [docs/ops.md](docs/ops.md) | 配置加载顺序、健康检查、可观测性、连接池、本地环境、部署 |
| [deploy/README.md](deploy/README.md) | 生产部署手册（compose / K8s / CI） |
