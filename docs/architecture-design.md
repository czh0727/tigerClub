# TigerClub 垂直社区化闲置交易平台架构设计

## 1. 项目定位

TigerClub 是一个面向垂直兴趣圈层的 ToC 闲置交易社区。项目可以选择一个更具体的品类落地，例如潮玩、摄影器材、数码外设、露营装备或球鞋周边。用户既可以像社区一样发布内容、关注用户、评论互动，也可以像交易平台一样发布闲置商品、私信沟通、下单成交、评价沉淀信用。

这个项目的目标不是做一个泛电商，而是用一个真实、可解释、适合校招生简历的业务场景，把两本 PDF 中适合校招项目的知识点落地：用户登录、内容发布、评论、关注关系、Feed、计数、排行榜、IM、搜索、Redis 缓存、Kafka 异步解耦、gRPC 微服务、限流、幂等、消息一致性、分库分表和读写分离。

## 2. 简历描述

TigerClub 是一个基于 Go + gRPC + Kafka + Redis + MySQL + Elasticsearch 的垂直闲置交易社区，支持用户注册登录、商品发布、内容互动、关注信息流、评论、收藏点赞、私信沟通、下单交易、搜索筛选、热门榜单和消息通知。系统采用微服务拆分，服务间通过 gRPC 通信，核心业务事件通过 Kafka 异步解耦，热点数据和计数使用 Redis 缓存，商品搜索使用 Elasticsearch，交易链路保证幂等和最终一致性。

## 3. 业务边界

### 3.1 核心用户角色

- 普通用户：浏览商品、发布闲置、评论互动、关注用户、收藏点赞、私信沟通、下单购买。
- 卖家用户：发布商品、管理库存、处理订单、回复咨询、确认发货。
- 审核人员：处理商品和内容审核、违规下架、风控标记。
- 平台运营：查看榜单、配置品类、管理推荐池、处理举报。

### 3.2 核心业务流程

1. 用户注册登录，获取访问令牌。
2. 用户发布闲置商品，商品进入待审核状态。
3. 审核通过后，商品进入可见状态，并投递商品发布事件。
4. Feed 服务消费发布事件，为关注者生成信息流。
5. Search 服务消费发布事件，构建搜索索引。
6. Counter 服务记录曝光、浏览、点赞、收藏、评论等计数。
7. 用户通过商品详情页发起私信，和卖家沟通。
8. 买家下单后，Order 服务创建订单并冻结商品库存。
9. 支付或确认成交后，订单进入交易完成流程。
10. Notify 服务异步通知买家、卖家和关注者。

## 4. 技术选型

| 层级 | 技术 | 用途 |
| --- | --- | --- |
| 编程语言 | Go | 校招友好、并发能力强、适合微服务 |
| 微服务通信 | gRPC + Protobuf | 服务间同步调用 |
| API 接入 | HTTP Gateway / BFF | 面向 App/Web/小程序聚合接口 |
| 消息队列 | Kafka | 业务事件、异步通知、削峰、数据同步 |
| 关系数据库 | MySQL | 用户、商品、订单、评论等核心数据 |
| 缓存 | Redis | 登录态、热点商品、计数、排行榜、Feed 缓存 |
| 搜索 | Elasticsearch | 商品搜索、筛选、关键词检索 |
| 对象存储 | MinIO 或云 OSS | 商品图片、用户头像、内容素材 |
| 观测 | Prometheus + Grafana + Jaeger | 指标、链路追踪、服务排障 |
| 部署 | Docker Compose | 校招生项目可本地一键启动 |

## 5. 总体架构

```mermaid
flowchart LR
    Client["App / Web / Mini Program"] --> Gateway["API Gateway / BFF"]
    Gateway --> Auth["Auth Service"]
    Gateway --> User["User Service"]
    Gateway --> Item["Item Service"]
    Gateway --> Feed["Feed Service"]
    Gateway --> Comment["Comment Service"]
    Gateway --> Order["Order Service"]
    Gateway --> Chat["Chat Service"]
    Gateway --> Search["Search Service"]

    Auth --> Redis[(Redis)]
    User --> MySQL[(MySQL)]
    Item --> MySQL
    Comment --> MySQL
    Order --> MySQL
    Feed --> Redis
    Search --> ES[(Elasticsearch)]
    Chat --> MySQL

    Item --> Kafka[(Kafka)]
    Comment --> Kafka
    Order --> Kafka
    Chat --> Kafka
    Kafka --> Notify["Notify Service"]
    Kafka --> Counter["Counter Service"]
    Kafka --> Search
    Kafka --> Feed

    Counter --> Redis
    Counter --> MySQL
    Notify --> Redis
```

### 5.1 架构原则

- 同步链路只保留用户必须等待的结果，例如登录、发布、下单。
- 非核心链路全部异步化，例如计数落库、通知、搜索索引、Feed 扩散。
- 数据库作为最终事实来源，Redis 和 Elasticsearch 作为读优化组件。
- 微服务拆分以业务边界为主，不为了拆而拆。
- 校招生版本不重点讲 DNS、多机房容灾、复杂数据库高可用，重点讲能实现、能压测、能解释的链路。

## 6. 服务拆分

### 6.1 API Gateway / BFF

职责：

- 接收 HTTP 请求，转换为内部 gRPC 调用。
- 聚合商品详情、用户资料、计数、评论摘要等多个服务数据。
- 处理基础鉴权、参数校验、灰度开关、接口限流。

典型接口：

- `GET /api/items/{id}`：商品详情聚合。
- `GET /api/feed/following`：关注流。
- `POST /api/orders`：创建订单。
- `GET /api/search`：商品搜索。

### 6.2 Auth Service

职责：

- 用户注册、登录、退出。
- 访问令牌和刷新令牌管理。
- 登录态缓存。
- 密码加盐哈希存储。

数据设计：

- `user_auth`：账号、手机号、邮箱、密码哈希、认证类型。
- `user_token`：刷新令牌、过期时间、设备信息。

缓存设计：

- `token:{access_token}` -> `user_id`，短 TTL。
- `refresh:{refresh_token}` -> `user_id + device_id`，长 TTL。

### 6.3 User Service

职责：

- 用户基础资料。
- 头像、昵称、简介。
- 用户信用分、交易统计。
- 关注数、粉丝数摘要。

核心表：

```sql
user_profile(
  id bigint primary key,
  nickname varchar(64),
  avatar_url varchar(255),
  bio varchar(255),
  credit_score int,
  created_at datetime,
  updated_at datetime
)
```

### 6.4 Item Service

职责：

- 发布闲置商品。
- 编辑商品信息。
- 商品上下架。
- 商品审核状态流转。
- 商品库存状态维护。

商品状态机：

```text
draft -> pending_audit -> online -> reserved -> sold
                       -> rejected
online -> offline
online -> deleted
reserved -> online
```

核心表：

```sql
item(
  id bigint primary key,
  seller_id bigint,
  category_id bigint,
  title varchar(128),
  description text,
  price decimal(10,2),
  status tinyint,
  stock int,
  city_code varchar(32),
  created_at datetime,
  updated_at datetime
)

item_media(
  id bigint primary key,
  item_id bigint,
  media_url varchar(255),
  sort_no int
)
```

发布成功后发送 Kafka 事件：

- `item.created`
- `item.updated`
- `item.online`
- `item.offline`

### 6.5 Audit Service

职责：

- 商品标题、描述、图片审核。
- 评论内容审核。
- 用户举报处理。
- 审核结果回调 Item/Comment 服务。

设计要点：

- 同步发布时只写入待审核状态，避免审核阻塞发布链路。
- 审核结果通过 Kafka 异步回写。
- 违规内容只做状态变更，不物理删除，便于申诉和追踪。

### 6.6 Relation Service

职责：

- 关注、取消关注。
- 查询关注列表、粉丝列表。
- 判断两个用户是否有关注关系。

存储方案：

- MySQL 保存完整关系，保证持久化。
- Redis ZSET 缓存活跃用户的关注列表。

Redis Key：

- `following:{user_id}`：用户关注的人，score 为关注时间。
- `followers:{user_id}`：用户粉丝，score 为关注时间。

### 6.7 Feed Service

职责：

- 关注流。
- 推荐流基础版本。
- 商品发布后的 Feed 扩散。

策略：

- 普通用户采用写扩散：商品上线后推送到粉丝收件箱。
- 大 V 用户采用读扩散：粉丝读取 Feed 时临时拉取大 V 发件箱。
- 活跃用户收件箱放 Redis，历史 Feed 落 MySQL。

Redis Key：

- `feed:inbox:{user_id}`：收件箱，ZSET，score 为发布时间。
- `feed:outbox:{user_id}`：发件箱，ZSET，score 为发布时间。

### 6.8 Comment Service

职责：

- 商品评论。
- 二级回复。
- 热评排序。
- 评论审核状态。

设计：

- 一级评论按时间分页。
- 二级评论按父评论聚合。
- 热评由点赞数、回复数、时间衰减计算。

核心表：

```sql
comment(
  id bigint primary key,
  item_id bigint,
  user_id bigint,
  parent_id bigint,
  root_id bigint,
  content varchar(1000),
  status tinyint,
  like_count int,
  reply_count int,
  created_at datetime
)
```

### 6.9 Counter Service

职责：

- 浏览数、点赞数、收藏数、评论数、成交数。
- 热点商品计数缓存。
- 异步批量落库。

设计：

- 高频计数先写 Redis。
- Kafka 定时聚合落 MySQL。
- 点赞、收藏需要幂等记录，防止重复计数。

Redis Key：

- `counter:item:{item_id}`：Hash，保存 view/like/favorite/comment。
- `liked:item:{item_id}`：Set 或 Bitmap，记录点赞用户。
- `fav:item:{item_id}`：Set 或 Bitmap，记录收藏用户。

### 6.10 Rank Service

职责：

- 热门商品榜。
- 热门卖家榜。
- 同城热度榜。
- 品类成交榜。

实现：

- Redis ZSET 保存实时榜单。
- 定时任务将榜单快照落库。
- 榜单分品类、城市、时间窗口，避免超大 Key。

Redis Key：

- `rank:item:hot:{category_id}:{date}`
- `rank:seller:deal:{category_id}:{date}`

### 6.11 Search Service

职责：

- 商品关键词搜索。
- 品类、价格、城市、成色筛选。
- 搜索结果排序。
- 商品索引同步。

实现：

- Item 服务发布商品事件到 Kafka。
- Search 服务消费事件后写入 Elasticsearch。
- 搜索结果只返回 item_id 列表，详情由 BFF 批量查询 Item 服务和 Counter 服务。

索引字段：

- `item_id`
- `title`
- `description`
- `category_id`
- `price`
- `city_code`
- `status`
- `created_at`
- `hot_score`

### 6.12 Chat Service

职责：

- 买卖双方私信。
- 会话列表。
- 消息已读回执。
- 系统命令消息。

设计：

- 单聊会话使用 `conversation_id`。
- 消息写入 MySQL。
- 在线推送可以用 WebSocket Gateway，离线通知走 Kafka。
- 每条消息使用全局递增 ID 或会话内递增序号保证顺序。

核心表：

```sql
conversation(
  id bigint primary key,
  buyer_id bigint,
  seller_id bigint,
  item_id bigint,
  last_message_id bigint,
  updated_at datetime
)

message(
  id bigint primary key,
  conversation_id bigint,
  sender_id bigint,
  content varchar(2000),
  msg_type tinyint,
  seq bigint,
  created_at datetime
)
```

### 6.13 Order Service

职责：

- 创建订单。
- 防重复下单。
- 商品库存冻结。
- 订单状态流转。
- 交易完成和取消。

订单状态机：

```text
created -> pending_pay -> paid -> shipped -> finished
created -> canceled
pending_pay -> timeout_closed
paid -> refunded
```

幂等设计：

- 客户端生成 `request_id`。
- 服务端保存 `user_id + request_id` 唯一键。
- Kafka 消费端使用 `event_id` 去重。

一致性设计：

- 下单同步写订单和商品状态。
- 通知、计数、卖家交易统计异步处理。
- 超时未支付通过延迟任务或扫描任务关闭订单，释放商品。

### 6.14 Notify Service

职责：

- 站内信。
- 私信离线提醒。
- 评论/点赞/收藏提醒。
- 订单状态提醒。

设计：

- 消费 Kafka 业务事件。
- 按用户通知偏好过滤。
- 站内信落库，Push/SMS 可先做 Mock。

### 6.15 ID Service

职责：

- 为用户、商品、订单、评论、消息生成唯一 ID。

方案：

- 校招生项目可实现简化 Snowflake。
- ID 包含时间戳、机器号、序列号。
- 重点讲趋势递增、避免数据库自增 ID 暴露规模、支持分库分表。

## 7. gRPC 接口设计

### 7.1 Item Service

```proto
service ItemService {
  rpc CreateItem(CreateItemRequest) returns (CreateItemReply);
  rpc GetItem(GetItemRequest) returns (GetItemReply);
  rpc BatchGetItems(BatchGetItemsRequest) returns (BatchGetItemsReply);
  rpc UpdateItemStatus(UpdateItemStatusRequest) returns (UpdateItemStatusReply);
}
```

### 7.2 Order Service

```proto
service OrderService {
  rpc CreateOrder(CreateOrderRequest) returns (CreateOrderReply);
  rpc GetOrder(GetOrderRequest) returns (GetOrderReply);
  rpc CancelOrder(CancelOrderRequest) returns (CancelOrderReply);
}
```

### 7.3 Counter Service

```proto
service CounterService {
  rpc IncrCounter(IncrCounterRequest) returns (IncrCounterReply);
  rpc GetItemCounters(GetItemCountersRequest) returns (GetItemCountersReply);
  rpc BatchGetItemCounters(BatchGetItemCountersRequest) returns (BatchGetItemCountersReply);
}
```

## 8. Kafka Topic 设计

| Topic | 生产者 | 消费者 | 用途 |
| --- | --- | --- | --- |
| `item-events` | Item | Feed, Search, Notify, Counter | 商品发布、更新、上下架 |
| `comment-events` | Comment | Counter, Notify, Audit | 评论创建、删除、审核 |
| `relation-events` | Relation | Feed, Notify | 关注、取关 |
| `counter-events` | Gateway/Counter | Counter, Rank | 浏览、点赞、收藏 |
| `order-events` | Order | Notify, Counter, User | 下单、成交、取消 |
| `chat-events` | Chat | Notify | 私信、已读 |
| `audit-events` | Audit | Item, Comment, Notify | 审核结果 |

消息规范：

```json
{
  "event_id": "唯一事件 ID",
  "event_type": "item.online",
  "aggregate_id": "业务主键",
  "occurred_at": "事件发生时间",
  "payload": {}
}
```

## 9. 数据库设计

### 9.1 初期单库多表

校招生版本先采用单库多表，保证实现完整：

- `user_profile`
- `user_auth`
- `item`
- `item_media`
- `comment`
- `relation`
- `favorite`
- `like_record`
- `order`
- `conversation`
- `message`
- `notify_message`
- `counter_snapshot`

### 9.2 分库分表演进

当数据量变大时，优先拆高增长表：

- `item`：按 `seller_id` 或 `item_id` 分片。
- `order`：按 `buyer_id` 或 `order_id` 分片。
- `comment`：按 `item_id` 分片。
- `message`：按 `conversation_id` 分片。
- `relation`：关注表和粉丝表分别建模，减少反向查询压力。

分片原则：

- 查询路径优先，避免为了均匀而牺牲核心查询。
- 分片键必须出现在大部分查询条件中。
- 避免跨库事务，跨服务一致性通过事件驱动和幂等补偿解决。

## 10. 缓存设计

### 10.1 商品详情缓存

Key：

- `item:detail:{item_id}`

策略：

- 查询先读 Redis，未命中读 MySQL。
- 更新商品后删除缓存，再由下次读取重建。
- 热点商品使用短 TTL + 随机过期时间，避免雪崩。

### 10.2 计数缓存

Key：

- `counter:item:{item_id}`

策略：

- 点赞、收藏、浏览写 Redis。
- 定时批量落库。
- 商品详情页展示时 Redis + DB 快照合并。

### 10.3 Feed 缓存

Key：

- `feed:inbox:{user_id}`

策略：

- 活跃用户收件箱保存在 Redis。
- 只保存 item_id 和 score，不存完整商品信息。
- 详情由 BFF 批量查询，避免 Feed 数据冗余太重。

### 10.4 缓存问题处理

- 缓存穿透：非法 ID 直接拦截；空结果短 TTL 缓存。
- 缓存击穿：热点 Key 使用互斥锁或 singleflight。
- 缓存雪崩：TTL 加随机值；核心热点提前预热。
- 缓存一致性：更新数据库后删除缓存，读请求懒加载重建。

## 11. 高并发场景设计

### 11.1 热门商品详情页

问题：

- 大量用户同时访问同一个商品。
- 浏览计数写压力大。
- 评论和计数需要展示实时感。

方案：

- 商品详情读 Redis。
- 浏览事件写 Kafka，不同步落库。
- 评论第一页缓存短 TTL。
- 计数从 Redis 读取，异步合并 DB 快照。

### 11.2 热门商品抢购

问题：

- 同一个高价值商品可能被多人同时下单。
- 不能超卖，不能重复下单。

方案：

- Redis 预扣库存或商品状态。
- Order 服务创建订单时使用唯一约束保证一个商品只能有一个有效订单。
- 请求带 `request_id` 做幂等。
- 支付超时关闭订单并释放商品。

### 11.3 Feed 扩散

问题：

- 大量粉丝用户的收件箱写入成本高。

方案：

- 普通用户写扩散。
- 大 V 用户读扩散。
- Kafka 拆分子任务，批量写 Redis。
- 失败任务进入重试队列。

### 11.4 评论高并发

问题：

- 热门商品评论增长快。
- 评论数和热评排序更新频繁。

方案：

- 评论主数据写 MySQL。
- 评论计数写 Redis。
- 热评榜使用 Redis ZSET。
- 审核异步处理，命中敏感规则时先隐藏。

## 12. 限流、熔断、降级

### 12.1 限流

限流位置：

- Gateway 按 IP、用户、接口限流。
- 下单接口更严格。
- 搜索接口限制频率和深分页。

算法：

- 单机令牌桶。
- Redis 计数器实现简单分布式限流。

### 12.2 熔断

场景：

- Search 服务异常时，商品详情页不能被拖垮。
- Notify 服务异常时，下单不能失败。

策略：

- gRPC 客户端设置超时。
- 连续失败触发熔断。
- 非核心服务失败时返回降级结果。

### 12.3 降级

降级示例：

- 搜索降级为仅按分类浏览。
- 推荐流降级为热门榜。
- 计数展示 DB 快照，不追求实时。
- 通知失败只记录待补偿任务。

## 13. 一致性与可靠性

### 13.1 接口幂等

- 发布商品：客户端 `draft_id` 防重复提交。
- 下单：`user_id + request_id` 唯一键。
- 点赞收藏：`user_id + item_id` 唯一键。
- Kafka 消费：`event_id` 去重表。

### 13.2 消息可靠性

- 业务写库成功后再发送事件，或使用本地消息表。
- 消费失败进入重试。
- 多次失败进入死信队列。
- 消费端必须幂等。

### 13.3 最终一致性

例子：商品发布后，搜索索引和 Feed 可能延迟数秒。

处理：

- 商品主状态以 MySQL 为准。
- 搜索和 Feed 通过事件最终同步。
- 后台提供补偿任务，扫描最近变更数据并修复索引。

## 14. 搜索与查询分离

### 14.1 查询分离

写链路：

```text
Item Service -> MySQL -> Kafka item-events
```

读链路：

```text
Search Service -> Elasticsearch -> item_id 列表 -> BFF 批量补详情
```

好处：

- 写入模型保持简单。
- 搜索模型按查询优化。
- ES 异常不会影响商品主数据。

### 14.2 深分页处理

- 普通用户只支持有限页数。
- 深分页使用 search_after。
- 后台运营查询走异步导出。

## 15. 观测与排障

### 15.1 日志

统一字段：

- `trace_id`
- `user_id`
- `service`
- `method`
- `cost_ms`
- `error_code`

### 15.2 指标

核心指标：

- QPS
- P95/P99 延迟
- 错误率
- Kafka 消费延迟
- Redis 命中率
- 下单成功率
- 搜索耗时

### 15.3 链路追踪

典型链路：

```text
Gateway -> Order Service -> Item Service -> MySQL -> Kafka -> Notify Service
```

链路追踪用于定位：

- 慢接口。
- gRPC 超时。
- Kafka 消费堆积。
- 下游服务异常。

## 16. 本地开发与测试

### 16.1 开发环境

使用 Docker Compose 启动：

- MySQL
- Redis
- Kafka
- Elasticsearch
- Jaeger

### 16.2 Mock 策略

- 图片审核、短信、Push 先用 Mock 服务。
- 支付回调用 Mock。
- 第三方登录用 Mock Provider。

### 16.3 测试重点

- 下单幂等测试。
- 点赞收藏重复请求测试。
- Kafka 消费重复消息测试。
- 缓存击穿压测。
- 搜索索引延迟补偿测试。

## 17. 项目里程碑

### 阶段一：最小闭环

- 用户注册登录。
- 发布商品。
- 商品列表和详情。
- 评论。
- 收藏点赞。
- 下单成交。

### 阶段二：社区能力

- 关注关系。
- 关注 Feed。
- 热门榜单。
- 私信。
- 通知。

### 阶段三：架构能力

- Kafka 事件驱动。
- Redis 缓存和计数。
- Elasticsearch 搜索。
- 幂等和最终一致性。
- 限流、熔断、降级。

### 阶段四：面试增强

- 压测报告。
- 链路追踪截图。
- Kafka 堆积和恢复演示。
- 缓存击穿防护演示。
- 分库分表设计说明。

## 18. 面试讲述主线

推荐讲法：

1. 我做的是一个垂直兴趣圈层的闲置交易社区，不是普通 CRUD。
2. 业务上同时有内容社区和交易闭环，所以有 Feed、评论、计数、私信、搜索、订单等模块。
3. 架构上用 gRPC 拆分服务，用 Kafka 解耦非核心链路，用 Redis 优化热点读写，用 ES 支撑搜索。
4. 我重点处理了热门商品详情页、抢购下单、Feed 扩散、计数异步落库和搜索索引同步。
5. 一致性上，订单和商品状态以 MySQL 为准，通知、计数、搜索、Feed 通过 Kafka 最终一致。
6. 稳定性上，核心接口有幂等、限流、超时、熔断和降级。

## 19. 与 PDF 知识点的对应关系

详细目录和映射见 `docs/pdf-directory-and-mapping.md`。本项目重点采用两本书中适合校招生项目的内容：登录服务、内容发布、评论、Feed、关系链、计数、排行榜、IM、Redis 缓存、Kafka、查询分离、分库分表、限流、熔断、接口 Mock 和测试环境隔离。

