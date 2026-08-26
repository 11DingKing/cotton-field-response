# 官方 Go 镜像，自带完整工具链；版本来自本项目实际 Go 工具链
FROM golang:1.26.6-bookworm

WORKDIR /app

# 先复制真实存在的依赖文件并下载依赖，保证容器内可离线构建和测试
COPY go.mod go.sum ./
RUN GOTOOLCHAIN=local go mod download

# 复制完整后端项目并按真实入口预编译
COPY . .
RUN GOTOOLCHAIN=local go build ./...

CMD ["bash"]
