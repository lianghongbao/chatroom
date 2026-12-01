-- migrations/20261026000003_conversation.sql
-- chatroom-conversation 空库初始化。表结构权威是 ent schema，改 schema 后重启服务
-- 即自动增量迁移，这里只用于不依赖 Go 运行时建空库。详见 migrations/README.md。

CREATE TABLE IF NOT EXISTS `conversations` (
    `id`          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键, 自增',
    `type`        TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '会话类型 1=单聊 2=群聊',
    `name`        VARCHAR(128) NOT NULL DEFAULT '' COMMENT '群名, 单聊为空, ≤ 128 字符',
    `owner_id`    CHAR(36) NOT NULL DEFAULT '' COMMENT '群主 uid, 单聊为空',
    -- 单聊的成员对键 "uid1,uid2"（两个 uid 升序）。群聊为 NULL。
    -- 唯一索引是「单聊唯一」的数据库级约束，并发建单聊时后到的一方被索引挡下。
    -- MySQL 唯一索引不约束 NULL，所以群聊互不冲突。
    `pair_key`    VARCHAR(80) DEFAULT NULL COMMENT '单聊成员对键 ''uid1,uid2'', 群聊为 NULL',
    `created_at`  TIMESTAMP NOT NULL COMMENT '创建时间',
    -- datetime(6) 微秒精度：秒精度下同一秒建的会话排序分不出先后。
    `updated_at`  DATETIME(6) NOT NULL COMMENT '最后活动时间',
    PRIMARY KEY (`id`),
    UNIQUE KEY `conversation_pair_key` (`pair_key`),
    KEY `conversation_updated_at` (`updated_at`),
    KEY `conversation_owner_id` (`owner_id`)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COMMENT = '会话表';

CREATE TABLE IF NOT EXISTS `conversation_members` (
    `id`              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键, 自增',
    `user_id`         CHAR(36) NOT NULL COMMENT '成员 uid',
    `unread_count`    INT NOT NULL DEFAULT 0 COMMENT '未读消息数',
    `joined_at`       TIMESTAMP NOT NULL COMMENT '加入时间',
    `conversation_id` BIGINT UNSIGNED NOT NULL COMMENT '会话 id',
    PRIMARY KEY (`id`),
    UNIQUE KEY `conversationmember_conversation_id_user_id` (`conversation_id`, `user_id`),
    KEY `conversationmember_user_id_conversation_id` (`user_id`, `conversation_id`)
    -- 故意不建外键。引用完整性靠应用层保证：成员行由 repo 在同一事务里
    -- 跟着会话一起写 / 删。
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COMMENT = '会话成员表';

-- 已读回执表。一条记录 = "某成员读到了某条消息"。
--
-- 存的是**锚点**而不是逐条记录：「读到了第 50 条」意味着第 1 到第 50 条都读过了。
-- 数据量是 O(成员数) 而不是 O(消息数 × 成员数)。
--
-- 放 conversation 服务而不是 message 服务：「谁读了」是会话成员关系，
-- 不是消息属性。
CREATE TABLE IF NOT EXISTS `read_receipts` (
    `id`              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键, 自增',
    `conversation_id` BIGINT UNSIGNED NOT NULL COMMENT '会话 id',
    -- 指向 message 服务的 messages.id —— 跨服务，所以这里不建外键。
    `message_id`      BIGINT UNSIGNED NOT NULL COMMENT '被读的消息 id',
    `user_id`         CHAR(36) NOT NULL COMMENT '读的人 uid',
    `read_at`         TIMESTAMP NOT NULL COMMENT '读的时间',
    PRIMARY KEY (`id`),
    -- 同一成员对同一条消息只留一条回执 —— 幂等写入的仲裁者。
    -- 没有它的话，重复调用 MarkMessagesRead 会不断插新行，回执表迅速膨胀。
    UNIQUE KEY `readreceipt_conversation_id_message_id_user_id` (`conversation_id`, `message_id`, `user_id`),
    -- "这条消息谁读了" —— 列某条消息的回执。
    KEY `readreceipt_conversation_id_message_id` (`conversation_id`, `message_id`),
    -- "这个人读过哪些消息" —— 拼消息列表的 read 标记时用。
    KEY `readreceipt_conversation_id_user_id_message_id` (`conversation_id`, `user_id`, `message_id`)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COMMENT = '已读回执表';
