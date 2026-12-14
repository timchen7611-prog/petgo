# 汪喵铺子 Go 后台

与现有 uni-app 前端、Java 后台使用同一套 `/admin-api` 契约。响应为 HTTP 200 的 `{code, msg, data}`。不要和 `backend/` 的 Java 进程同时占用 8080。

## 本地启动

需要 Go 1.22 及以上。在 `backend-go` 目录执行：

```powershell
go run ./cmd/server
```

默认使用纯 Go SQLite，数据文件在 `data/petdb.sqlite`，不需要安装 C 编译器、MySQL 或 Redis。

- API：`http://localhost:8080/admin-api`
- 健康检查：`http://localhost:8080/admin-api/actuator/health`

演示账号与 Java 后台相同：

| 角色 | 账号 | 密码 |
| --- | --- | --- |
| 宠物主 | `owner` | `owner123` |
| 兽医 | `vet` / `vet2` / `vet3` | `vet123` |
| 管理员 | `admin` | `admin123` |

空库第一次启动会写入这些账号，以及演示宠物“小白”。前端 `.env.development.local` 继续指向 `http://127.0.0.1:8080/admin-api/` 即可联调。

## 环境变量

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `APP_ENV` | `dev` | `prod` 时关闭自动改表，并要求自行提供密钥和 MySQL |
| `SERVER_PORT` | `8080` | 监听端口 |
| `DB_DRIVER` | `sqlite` | `sqlite` 或 `mysql` |
| `DB_DSN` | 本地 SQLite 文件 | MySQL 示例见下文 |
| `TOKEN_SECRET` | 开发用固定值 | 生产必须改成足够长的随机串 |
| `UPLOAD_DIR` | `./uploads` | 本地上传目录 |
| `PUBLIC_BASE_URL` | `http://localhost:8080/admin-api` | 文件访问地址前缀 |
| `ALLOWED_ORIGIN_PATTERNS` | `*` | 逗号分隔的来源，`*` 表示全部 |
| `PLATFORM_FEE_RATE` | `0.30` | 平台抽成 |
| `ORDER_TIMEOUT_SCAN_MS` | `30000` | 超时订单扫描间隔 |

MySQL 可以复用 Java 目录里的 Compose（宿主机端口 3307）：

```powershell
$env:APP_ENV="dev"
$env:DB_DRIVER="mysql"
$env:DB_DSN="wangmiao:wangmiao_dev@tcp(127.0.0.1:3307)/wangmiao_pet?charset=utf8mb4&parseTime=true&loc=Asia%2FShanghai"
go run ./cmd/server
```

`APP_ENV=prod` 不会自动改表。可以先用 `APP_ENV=dev` 连上 MySQL 创建表，再改为 `prod` 启动。生产环境必须设置不同于开发默认值的 `TOKEN_SECRET`。

## 行为边界

支付、微信登录、OCR、银行打款仍是本地模拟，不会产生真实交易。问诊消息的 SSE 只在当前进程内广播。普通问诊 25 元、紧急问诊 35 元；待接单超时全额退款并发放 3 元券。

## 测试

```powershell
go test ./...
```
