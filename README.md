# CampusSpace — 基于 K3s + CI/CD + 可观测性栈的云原生微服务实践平台

`IB00244《云计算与边缘计算》` 期末综合实践项目：**校园自习室与场地预约平台**（云原生架构师视角）。

## 1. 系统架构与核心组件

- **基础设施**：单节点阿里云 ECS（2C2G Ubuntu 22.04 + 3 GB Swap），部署轻量化 CNCF 认证 Kubernetes 发行版 **K3s**（含内置 Traefik Ingress、Metrics Server、Local-Path 存储卷）。
- **命名空间逻辑隔离**：
  - `app-prod`：前端 Web SPA (`web` × 2)、Go 认证微服务 (`auth-svc` × 2)、Go 核心预约微服务 (`core-svc`，HPA 托管 `2 → 6 Pods`)、Go 异步通知与统计微服务 (`worker-svc` × 2)。
  - `data-infra`：MySQL 8.0 (`StatefulSet` + Local-Path PVC + `CronJob` 每日逻辑备份)、Redis 7 (`Deployment` + AOF PVC，热点缓存 + JWT 黑名单 + 异步消息队列)。
  - `observability`：Node Exporter + Prometheus（指标采集与服务自动发现）+ Loki & Promtail（轻量化日志聚合）+ Grafana（预置监控大屏，公网 `/grafana` 暴露）。
- **自动化 CI/CD**：GitHub Actions 自动完成 `go vet` 检查、多阶段 Docker 镜像构建（镜像体积从 ~850 MB 瘦身至 ~18 MB）、推送至容器镜像仓库，并触发 K3s 零停机滚动更新（Rolling Update）。

## 2. 目录结构

```text
campus-space/
├── .github/workflows/ci-cd.yml     # GitHub Actions 自动化构建与 K3s 滚动发布
├── services/
│   ├── go.mod                      # Go 1.23 微服务单仓模块
│   ├── Dockerfile                  # 统一多阶段构建 Dockerfile (ARG SERVICE=...)
│   ├── internal/obs/               # Prometheus 指标中间件、JSON 结构化日志、X-Pod-Name
│   ├── internal/db/                # MySQL/Redis 连接池、自动建表与 8 个校园场地种子数据
│   ├── cmd/auth-svc/               # 认证与 JWT 鉴权微服务 (:8001)
│   ├── cmd/core-svc/               # 场地查询(Redis缓存)、事务防超卖预约、HPA压测端点 (:8002)
│   ├── cmd/worker-svc/             # Redis 队列消费、异步预约通知落库 (:8003)
│   └── web/                        # 零外链纯原生前端 SPA + Nginx 配置
├── deploy/k3s/
│   ├── 00-namespaces.yaml
│   ├── 01-config-secret.yaml
│   ├── 10-mysql.yaml
│   ├── 11-redis.yaml
│   ├── 20-microservices.yaml       # 4 服务 Deployment + core-svc HPA + Traefik Ingress
│   └── 30-observability.yaml       # Node Exporter + Prometheus + Loki + Promtail + Grafana
└── loadtest/
    ├── k6-hpa-test.js              # k6 阶梯并发压测脚本
    └── stress.py                   # Python 无依赖并发压测与 Pod 轮询统计脚本
```

## 3. 快速演示账号与访问入口

- 公网应用入口：`http://8.163.119.43/`
- 公网 Grafana 监控大屏：`http://8.163.119.43/grafana/`（匿名只读浏览）
- 演示学生账号：`20230001` / 密码：`123456`
