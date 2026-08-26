# 棉田生产事件协同响应服务

这是一个面向区域棉农、基层农技员、植保专家和区域负责人的 Go 后端服务。系统围绕田块、作物批次、现场照片、症状、诊断、处置和复查，提供受区域与阶段约束的生产事件协同流程。

## 核心能力

- 事件从提交、材料校验、分级分派、专家接诊、会诊确认、措施执行、复查关闭到异常重开的完整状态流。
- SQLite 真实关系持久化、版本化 migration、外键、部分唯一索引、乐观版本和跨实体事务。
- 专家 15 分钟粒度时段占用、同田块批次开放事件唯一性和有限会诊席位的数据库裁决。
- 服务端可撤销会话、过期清理、四类业务角色、区域和对象归属授权。
- 持久化 outbox worker 负责图片处理、通知续办、超期升级、复查提醒和季节风险汇总。
- 所有业务变更和数据访问写入带操作者、对象、结果与请求 ID 的审计事件。

## 环境要求

- Go 1.26.6（`go.mod` 语言版本为 1.26.0）
- Docker 29 或兼容版本（可选）

服务不依赖外部在线 API。数据库使用 `modernc.org/sqlite` 驱动，默认文件为 `./data/cotton.db`。

## 本地运行

```bash
cp .env.example .env
go mod download
go run ./cmd/server
```

配置通过环境变量读取：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | HTTP 监听地址 |
| `DATABASE_PATH` | `./data/cotton.db` | SQLite 文件路径 |
| `SESSION_TTL` | `12h` | 登录会话有效期 |
| `WORKER_INTERVAL` | `5s` | 空队列轮询间隔 |
| `CONSULTATION_CAPACITY` | `3` | 单事件会诊席位上限 |

首次启动会创建演示区域、田块、作物批次和四个角色账号。邮箱分别为 `farmer@example.test`、`tech@example.test`、`expert@example.test` 和 `manager@example.test`，本地演示密码为 `Cotton2026Demo`。生产部署应通过独立初始化流程替换演示身份。

## HTTP 接口

- `GET /healthz`：进程存活检查。
- `GET /readyz`：数据库依赖就绪检查。
- `POST /v1/login`、`POST /v1/logout`、`GET /v1/me`：会话生命周期。
- `POST /v1/incidents`：携带 `Idempotency-Key` 提交现场事件和照片。
- `GET /v1/incidents`、`GET /v1/incidents/{id}`：按授权区域、角色、田块和状态查询。
- `POST /v1/incidents/{id}/transition`：材料校验、分级、执行、复查与关闭等通用合法流转。
- `POST /v1/incidents/{id}/assign`、`POST /v1/incidents/{id}/accept`：专家分派和接诊。
- `POST /v1/incidents/{id}/consultations`：申请会诊席位。
- `POST /v1/incidents/{id}/diagnosis`：原子保存诊断、处置、复查计划和提醒任务。
- `GET /v1/audit`：区域负责人读取审计链。

错误响应统一包含稳定 `code`、可读 `message` 和 `request_id`。客户端可以在请求中传入 `X-Request-ID` 关联业务日志。

## 测试与质量检查

```bash
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go build ./...
```

测试使用临时真实 SQLite 文件，覆盖 migration、重启恢复、事务回滚、并发裁决、角色权限、HTTP 契约、会话撤销与过期、worker 重试和取消。测试不依赖网络，也不跳过数据库集成用例。

## Docker

生产镜像默认启动 `./cotton-server`：

```bash
docker build --platform linux/amd64 -t cotton-field-response:amd64 .
docker run --rm -p 8080:8080 cotton-field-response:amd64
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
```

评测工具链镜像使用 `benzhi.Dockerfile` 和 `build_benzhi_docker.sh`，它保留完整 Go 工具链并预下载依赖。
