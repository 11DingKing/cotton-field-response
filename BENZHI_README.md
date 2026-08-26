# BENZHI_README

这是一个服务于区域棉田生产事件诊断、处置与复查协作的 Go 后端项目。

## 环境要求

- Go 1.26.6，`go.mod` 声明 Go 1.26.0。
- 项目根目录包含真实入口 `cmd/server`，运行时使用 SQLite 文件数据库。

## 标准构建、运行和测试命令

进入容器后执行：

```bash
# 编译
cd /app && GOTOOLCHAIN=local go build ./...

# 启动
cd /app && DATABASE_PATH=/tmp/cotton.db HTTP_ADDR=:8080 GOTOOLCHAIN=local go run ./cmd/server

# 测试
cd /app && GOTOOLCHAIN=local go test ./... -count=1
cd /app && GOTOOLCHAIN=local go test -race ./... -count=1
```

## Docker 构建和进入容器

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh cotton-field-response-benzhi-amd64 linux/amd64
./build_benzhi_docker.sh cotton-field-response-benzhi-arm64 linux/arm64
docker run -it --platform linux/amd64 cotton-field-response-benzhi-amd64:latest
docker run -it --platform linux/arm64 cotton-field-response-benzhi-arm64:latest
```
