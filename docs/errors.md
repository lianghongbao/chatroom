# 错误码总表

所有失败的 HTTP 响应都是同一个结构 —— Kratos v3 内置的 `errors.Error`，
由框架自带的 `DefaultErrorEncoder` 输出，仓库里没有自定义 error encoder。

```json
{"code": 401, "reason": "USER_BAD_CREDENTIALS", "message": "invalid username or password"}
```

| 字段 | 说明 |
|---|---|
| `code` | HTTP 状态码，与响应的实际状态一致 |
| `reason` | 机器可读的业务错误原因。**跨服务契约** —— 前端按它分支 |
| `message` | 人类可读描述。仅供展示，**不保证稳定**，不要拿它做判断 |
| `metadata` | 可选的附加信息，多数响应不带 |

`reason` 是契约，`message` 不是。改文案不影响前端。

## 成功响应没有包装层

失败有信封，成功没有 —— 成功响应就是 proto message 本身：

```json
{"conversations": [{"id": 1, "type": 1, "member_count": 2}]}
```

判断成功看 HTTP 状态码（2xx），不靠 body。gRPC 侧同样如此 —— 契约包
（`api/<域>/service/v1/`）里定义的 Reply message 就是完整响应。

## 框架级原因（`COMMON_*`）

定义在 **`chatroom/pkg/errors`** —— 纯 Go 枚举，不是 proto。
之所以不放 proto：这些原因与具体业务无关，各域的 proto 不该 import 彼此。

| reason | HTTP | 触发场景 |
|---|---|---|
| `COMMON_UNSPECIFIED` | — | 未指定。不会真的返回 |
| `COMMON_UNAUTHENTICATED` | 401 | 缺 Bearer token、token 签名不对、token 过期 |
| `COMMON_PERMISSION_DENIED` | 403 | 已认证但无权限 |
| `COMMON_INTERNAL_TOKEN_INVALID` | 403 | 内部端点缺内部凭证或凭证不对 |
| `COMMON_UPSTREAM_UNAVAILABLE` | 503 | 上游服务不可达 |
| `COMMON_RATE_LIMITED` | 429 | 限频命中（框架层判定） |
| `COMMON_INVALID_ARGUMENT` | 400 | 参数非法（框架层判定） |
| `COMMON_TIMEOUT` | 504 | 超时 |

另有一个不在 `pkg/errors` 枚举里的：`INVALID_TOKEN`（401）——
access token 签名不对时由 `pkg/middleware` 直接产生。

## 域特有原因

定义在各域的 `api/<域>/service/v1/error_reason.proto`。
命名规则 `<DOMAIN>_<CAUSE>`，与 `COMMON_*` 同名不同义。

### user 域

| reason | HTTP | 含义 |
|---|---|---|
| `USER_NOT_FOUND` | 404 | 用户不存在 |
| `USER_INVALID_ARGUMENT` | 400 | 参数非法 |
| `USER_ALREADY_EXISTS` | 409 | 用户名已被占用 |
| `USER_BAD_CREDENTIALS` | 401 | 用户名或密码错误 |
| `USER_LOGIN_LOCKED` | 429 | 登录失败次数超限，账号临时锁定 |
| `USER_REFRESH_INVALID` | 401 | refresh token 无效或已过期 |
| `USER_TOKEN_BLACKLISTED` | 401 | token 已被吊销（登出后使用） |
| `USER_INVALID_OLD_PASSWORD` | 401 | 改密时旧密码错误（不与 `USER_BAD_CREDENTIALS` 区分） |
| `USER_BANNED` | 403 | 账号被禁用 |
| `USER_PHONE_TAKEN` | 409 | 手机号已被占用 |
| `USER_STORAGE_NOT_CONFIGURED` | 503 | 对象存储未配置，头像上传不可用 |
| `USER_UPLOAD_EXT_NOT_ALLOWED` | 400 | 文件后缀不在白名单 |
| `USER_UPLOAD_OBJECT_NOT_FOUND` | 400 | OSS 上没有该对象（客户端没真上传） |
| `USER_UPLOAD_OBJECT_MISMATCH` | 400 | 对象大小或类型与上传策略不符 |
| `USER_UPLOAD_URL_INVALID` | 400 | 地址不是本系统签发的 |
| `USER_RATE_LIMITED` | 429 | 触发限频 |

### friend 域

| reason | HTTP | 含义 |
|---|---|---|
| `FRIEND_NOT_FOUND` | 404 | 好友关系不存在 |
| `FRIEND_INVALID_ARGUMENT` | 400 | 参数非法 |
| `FRIEND_ALREADY_FRIENDS` | 409 | 双方已是好友 |
| `FRIEND_ALREADY_APPLIED` | 409 | 同方向的申请已存在，等待对方处理 |
| `FRIEND_PENDING_NOT_FOUND` | 404 | 待处理申请不存在（已撤回 / 已处理） |
| `FRIEND_NOT_RECIPIENT` | 403 | 操作者不是该申请的目标方 |
| `FRIEND_SELF` | 400 | 不能加自己 |
| `FRIEND_RATE_LIMITED` | 429 | 触发限频 |

### conversation 域

| reason | HTTP | 含义 |
|---|---|---|
| `CONVERSATION_NOT_FOUND` | 404 | 会话不存在，**或对调用方不可见**（两者折叠成同一个原因） |
| `CONVERSATION_INVALID_ARGUMENT` | 400 | 参数非法 |
| `CONVERSATION_NOT_MEMBER` | 403 | 调用方不是会话成员 |
| `CONVERSATION_ALREADY_MEMBER` | 409 | 已经是成员 |
| `CONVERSATION_OWNER_CANNOT_LEAVE` | 400 | 群主不能退群（须先转让或解散） |
| `CONVERSATION_NOT_OWNER` | 403 | 只有群主能做的操作 |
| `CONVERSATION_MEMBER_LIMIT` | 400 | 群成员数达上限 |
| `CONVERSATION_EMPTY` | 400 | 群至少要有 1 个成员 |
| `CONVERSATION_NOT_GROUP` | 400 | 单聊不支持成员增删 |
| `CONVERSATION_USER_NOT_FOUND` | 400 | 待添加的成员里有不存在的用户 |
| `CONVERSATION_UNREAD_CONFLICT` | 409 | 未读数并发更新冲突 |
| `CONVERSATION_STORAGE_NOT_CONFIGURED` | 503 | 对象存储未配置 |
| `CONVERSATION_UPLOAD_EXT_NOT_ALLOWED` | 400 | 群头像文件后缀不在白名单 |
| `CONVERSATION_UPLOAD_URL_INVALID` | 400 | 群头像地址不是本系统签发的 |
| `CONVERSATION_UPLOAD_OBJECT_NOT_FOUND` | 400 | OSS 上没有该对象 |
| `CONVERSATION_UPLOAD_OBJECT_MISMATCH` | 400 | 对象大小或类型与策略不符 |

### message 域

| reason | HTTP | 含义 |
|---|---|---|
| `MESSAGE_NOT_FOUND` | 404 | 消息不存在 |
| `MESSAGE_INVALID_ARGUMENT` | 400 | 参数非法 |
| `MESSAGE_NOT_MEMBER` | 403 | 调用方不是会话成员 |
| `MESSAGE_CONTENT_TOO_LONG` | 400 | 消息内容超长 |
| `MESSAGE_CONVERSATION_UNAVAILABLE` | 503 | 会话服务不可达，无法确认成员身份 |
| `MESSAGE_STORAGE_NOT_CONFIGURED` | 503 | 对象存储未配置 |
| `MESSAGE_UPLOAD_EXT_NOT_ALLOWED` | 400 | 图片文件后缀不在白名单 |
| `MESSAGE_UPLOAD_URL_INVALID` | 400 | 图片地址不是本系统签发的 |
| `MESSAGE_UPLOAD_OBJECT_NOT_FOUND` | 400 | OSS 上没有该对象 |
| `MESSAGE_UPLOAD_OBJECT_MISMATCH` | 400 | 对象大小或类型与策略不符 |
| `MESSAGE_VIDEO_UPLOAD_EXT_NOT_ALLOWED` | 400 | 视频文件后缀不在白名单 |
| `MESSAGE_VIDEO_UPLOAD_URL_INVALID` | 400 | 视频地址不是本系统签发的 |
| `MESSAGE_VIDEO_UPLOAD_OBJECT_NOT_FOUND` | 400 | OSS 上没有该视频对象 |
| `MESSAGE_VIDEO_UPLOAD_OBJECT_MISMATCH` | 400 | 视频对象大小或类型与策略不符 |
| `MESSAGE_REVOKED` | 400 | 消息已撤回，不能再撤回或编辑 |
| `MESSAGE_NOT_SENDER` | 403 | 只有发送者能撤回 / 编辑自己的消息 |
| `MESSAGE_REVOKE_TIMEOUT` | 400 | 超出撤回时间窗 |
| `MESSAGE_EDIT_NOT_SUPPORTED` | 400 | 该消息类型不支持编辑（仅文本可编辑） |
| `MESSAGE_EDIT_TIMEOUT` | 400 | 超出编辑时间窗 |

## 不存在的会话一律折叠成 404

会话存在与否、有没有权限访问，对外都是 `CONVERSATION_NOT_FOUND`（404）。
返回「存在但你不是成员」等于泄露了会话的存在性 —— 遍历 id 就能枚举出
哪些会话真实存在。

例外：`ListMembers` 返回 `CONVERSATION_NOT_MEMBER`（403），因为调用方已经是
会话成员，语义上没有泄露风险。

## 改错误码的流程

`reason` 是**跨服务契约** —— 改了会让还在跑旧版本的服务对不上。

1. 改 `api/<域>/service/v1/error_reason.proto`，**追加**新枚举值，不要改已有值。
2. 在该域 `internal/biz/` 里定义对应的 `kratoserrors` 变量。
3. 跑 `make api` 重新生成契约。
4. 更新本文档的表格。
5. 更新前端 `src/utils/errors.ts` 里的文案映射。

枚举值**只追加不改**：proto3 的枚举序号是跨服务契约的一部分，
改序号会让新旧版本互相误解。

## OpenAPI 里看不到

每个域的 `api/<域>/service/openapi.yaml` 里只有 200 响应 —— 错误响应不在契约里。

这是工具链的现状，不是疏漏：`protoc-gen-openapi` 只声明成功响应，
`google.api.http` 注解本身也没有描述错误响应的字段。整条 Kratos v3 工具链
都没有表达「某个端点会以 4xx 失败」的地方。

所以错误的契约在**本文档**里 —— 每个 reason 对应哪个端点、返回什么状态码，
这里说得比 openapi.yaml 细（openapi.yaml 里没有哪个端点会返 429 的信息，
这里有）。前端按 `reason` 分支，也不读 openapi.yaml。
