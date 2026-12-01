# 消息状态机

消息发出之后还能对它做什么：**撤回**、**编辑**、**已读回执**。

实现分两个服务：

| 能力 | 住在哪 | 为什么 |
|---|---|---|
| 撤回 / 编辑 | message 服务 | 消息属性 —— 改的是 `messages` 表的字段 |
| 已读回执 | conversation 服务 | 「谁读了」是**会话成员关系**，不是消息属性 |

## 消息状态

`messages.status` 三个值：

| 值 | 含义 |
|---|---|
| 1 | 正常 |
| 2 | 已撤回 |
| 3 | 已编辑 |

另外两列是时间戳：`revoked_at`（撤回时间）、`edited_at`（最后编辑时间）。
都是可空的 —— NULL 表示「没发生过」。撤回会**清空 content**，编辑会**覆盖 content**。

## 撤回

**只有发送者能撤回**，且只在**发送时间之后**的时间窗内（默认 2 分钟）。

窗口从**发送时间**算，不是从「第一次尝试撤回」算 —— 后者会让反复失败重试
无限延长窗口，等于没有窗口。

撤回是**幂等**的：撤回过的消息再撤一次，返回已撤回状态而不是报错。
客户端网络抖动时会重试，报错会让用户以为撤回失败了。

已撤回的消息**不能编辑** —— 撤回的语义是「这条消息不算数了」。

时间窗用条件 UPDATE 保证并发安全：

```sql
UPDATE messages SET status = 2, content = '', revoked_at = ? WHERE id = ? AND status != 2
```

影响行数为 0 说明被别人抢先撤了，回查一次拿当前状态。

## 编辑

**只有发送者能编辑**，且只在时间窗内（默认 2 分钟）。

**只有文本消息能编辑**。图片 / 表情 / 视频的 content 是 URL 或表情字符，
改了就对不上上传时签发的凭证校验 —— 而且改了也没意义，要换内容直接重发一条。

编辑多次是允许的：`edited_at` 记的是**最后一次**编辑时间，
`status` 保持「已编辑」。

## 已读回执

### 锚点语义

回执存的是**锚点**，不是逐条记录：「某成员读到了第 N 条消息」。

```
conversation_id | message_id | user_id | read_at
       10       |     50     |  alice  | ...
```

「读到了第 50 条」意味着第 1 到第 50 条都读过了。

**为什么不用逐条记录**：数据量是 O(消息数 × 成员数)。一个千人群，
逐条记录比消息表大一个数量级；锚点只有 O(成员数) 行。

**为什么锚点要存在 conversation 服务**：message 服务才知道
「消息 id → 真实存在」的映射（消息 id 是全局自增主键，不连续）。
conversation 服务只存「读到了哪条」，message 服务拉消息列表时
自己按 id ≤ 锚点过滤。

### 幂等

`(conversation_id, message_id, user_id)` 上有唯一索引 —— 它是「同一条消息
被同一个人读多次只留一条回执」的仲裁者。

repo 里先 `Exist` 再插，而不是「插了看报错」：冲突是**正常情况**
（重复标记已读），不该走错误路径。并发下两个请求同时通过 Exist 检查，
唯一索引挡下一个，`ent.IsConstraintError` 认下来当成功。

### 降级

回执记录失败**不影响**未读数清零 —— 未读数是角标，回执是精确记录，
两者独立降级比强绑在一起好。

回执的写发生在 conversation 服务（跨进程），message 服务是调用方。
下游不可达时 message 服务记 warn 并继续清未读数。

## 时间窗配置

message 服务的 `config.yaml`：

```yaml
message_state:
  revoke_window: "${MESSAGE_REVOKE_WINDOW:120s}"
  edit_window: "${MESSAGE_EDIT_WINDOW:120s}"
  track_read_receipts: true
```

时长用 **proto 格式**（`120s`），不是 `30m` —— protojson 只认 s/ms/us/ns。

配置漏填不会把功能关掉：零值回退到代码里的默认窗（2 分钟）。
`track_read_receipts` 用「禁用标志」的语义 —— 缺省是**开着**。

## 广播

撤回和编辑都走**同一个** `message` 帧广播出去，客户端按 `message_id`
找到本地那条消息，改状态。

没有单独的 revoke / edit 帧类型 —— 多一套帧类型会让客户端多一套分支，
消息列表里还容易漏处理。

广播失败**不影响**操作本身：状态已经落库了，客户端重拉历史也能看到。
广播是「实时通知」，不是正确性的一部分。

## 端点

| 端点 | 说明 |
|---|---|
| `POST /api/message/revoke` | 撤回消息 |
| `POST /api/message/edit` | 编辑消息 |
| `POST /api/message/read_receipts` | 标记已读（记回执 + 清未读数） |
| `GET /api/message/read_receipts` | 查某条消息谁读了 |

conversation 侧有 3 个**内部端点**（`X-Internal-Token` 凭证，不对终端用户开放）：
`MarkMessagesRead`、`ListReadReceipts`、`ListReadMessageIDs`。
