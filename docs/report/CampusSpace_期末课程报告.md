<!--
================================================================================
IB00244《云计算与边缘计算》期末课程报告（Markdown 原稿）
对应官方排版要求（E:\lab\cloud\final\refer\期末论文要求.pdf）：
- 封面：采用《深圳技术大学考试答题纸（以论文、报告等形式考核专用）》首页模板
- 页边距：上下 2.5 cm，左右 3.0 cm
- 页眉：居中报告标题（5号宋体）；页脚：居中页码
- 章节标题：主章节 2 号黑体；子章节 3 号黑体
- 正文：宋体 / Times New Roman，小 4 号，1.5 倍行距，首行缩进 2 字符，段间距 1 段
- 图表：居中对齐，清晰标题与注释；参考文献：GB/T 7714—2015
================================================================================
-->

<div align="center">

# 深圳技术大学考试答题纸
### （以论文、报告等形式考核专用）

**二〇二六～二〇二七 学年度第 1 学期**

| 项目 | 内容 | 项目 | 内容 |
| :--- | :--- | :--- | :--- |
| **课程编号** | `IB00244` | **课程名称** | 云计算与边缘计算 |
| **主讲教师** | 李凌杰 | **评分** | |
| **学号** | （请填写学号） | **姓名** | （请填写姓名） |
| **专业年级** | （请填写专业与年级） | **提交日期** | 2026 年 12 月 |

</div>

---

<div align="center">

# 云计算综合实践报告
## 基于 K3s + CI/CD + 可观测性栈的校园自习室与场地预约云原生微服务平台设计与实践（CampusSpace）

</div>

---

### 摘要

在高校信息化建设持续深化的背景下，图书馆自习室、研讨室及开放实验室等校园公共空间在考试周、选课季和答辩季常面临显著的突发高并发预约流量冲击。传统的单体应用部署方式普遍存在水平扩展困难、静态资源与业务耦合紧密、版本发布易引发服务中断以及运行时状态缺乏可观测性等工程痛点。围绕“假如我是云原生架构师”的课程综合实践主题，本文设计并落地了一套全栈自研、真实部署于公有云环境的云原生微服务实践平台——**CampusSpace（校园自习室与场地预约平台）**。

系统后端采用 Go 1.23 语言按领域边界拆分为认证鉴权服务（`auth-svc`）、核心预约服务（`core-svc`）和异步通知服务（`worker-svc`），配合原生零 CDN 前端单页应用（`web`），构成松耦合、可独立演进的微服务体系；数据基础设施层采用 MySQL 8.0 StatefulSet 保障预约强一致事务防超卖与每日定时逻辑备份，并引入 Redis 7 实现 Cache-Aside 旁路缓存、JWT 主动注销黑名单及异步事件削峰队列。在云原生基础设施层面，本文在阿里云华南广州节点（2 核 4 GiB ECS，公网 IP `8.163.119.43`）构建轻量化 K3s（`v1.37.4+k3s1`）集群，结合 Traefik 七层网关、HorizontalPodAutoscaler（HPA v2）自动弹性伸缩、GitHub Actions + GHCR 自动化 CI/CD 滚动发布流水线以及 Prometheus + Loki + Promtail + Grafana（PLG）轻量化可观测性栈，打通了从代码提交到生产可观测的完整工程闭环。

生产环境压测与实测验证表明：通过多阶段静态编译构建，Go 微服务运行镜像体积由约 850 MB 压缩至 **7.76~7.79 MB**（降幅达 **99.1%**），单 Pod 稳态内存仅占用 **3~10 MiB**；在 16 并发读压测下，系统实现 **193.0 QPS**、P50 延迟 **29.6 ms**、Redis 缓存命中率 **99.94%** 及双副本 **50.0% / 50.0%** 精确负载均衡；在 70 秒高并发计算压测下，HPA 于 45 秒内完成 `core-svc` 从 **2 Pods → 4 Pods → 6 Pods** 的全自动弹性扩容，累计处理 **5,764 次请求且错误率为 0%**；经由容器内存软上限（`GOMEMLIMIT`）调优与节点规格治理，全栈 19 个 Pod 连续稳定运行超过 36 小时零重启，宿主机 Swap 占用始终为 **0 B**。本文完整梳理了架构设计、详细实现、生产部署与排障调优过程，为资源受限场景下的轻量化云原生架构落地提供了可复现的工程范式。

**关键词**：云原生架构；K3s；微服务；CI/CD；水平自动扩缩容（HPA）；可观测性；Go 语言

---

## 1. 引言

### 1.1 实践背景与业务痛点

高校图书馆自习区、公共教学楼研讨室、学院开放实验室以及线上答辩静音舱等空间资源，是支撑学生日常自主学习、小组协作与科研实训的关键载体。然而，高校场地预约场景具有鲜明的“潮汐式突发流量”与“高并发写冲突”特征：每逢期末复习周、考研冲刺期或大型答辩前夕，大量学生会在同一整点集中刷新空位余量并抢占热门席位。传统基于单机部署的校园预约系统往往暴露出四类突出问题：

1. **架构耦合与扩容僵化**：前端静态资源、身份鉴权、预约事务与消息通知打包在同一单体进程中，无法针对高负载的“查询/预约”热点链路独立实施水平扩展，资源利用率低且单点故障影响全局。
2. **并发读压与超卖风险**：高频刷新余量直接穿透至关系型数据库，易引发连接池耗尽；若缺乏数据库事务级并发控制，多用户同时预约最后一席时极易出现席位“超卖”或重复预约的数据一致性事故。
3. **手工运维与发布停机**：依赖人工打包、手动上传与直接重启服务进程的传统交付模式，不仅效率低下、易发生环境漂移（“在我机器上能跑”），更会在版本升级窗口造成业务中断。
4. **运行态黑盒化**：缺乏统一的指标采集与集中式日志聚合体系，一旦线上出现响应延迟飙升、内存泄漏或 Pod 异常重启，运维人员难以快速定位故障根因，更无法在流量高峰前实现自动弹性兜底。

### 1.2 “假如我是云原生架构师”的设计目标

云原生计算基金会（CNCF）将云原生定义为：“云原生技术有利于各组织在公有云、私有云和混合云等新型动态环境中，构建和运行可弹性扩展的应用；容器、服务网格、微服务、不可变基础设施和声明式 API 是这一方法的典型代表”[1]。围绕课程《云计算与边缘计算》的综合实践要求，本文以“假如我是云原生架构师”为工程视角，设定了以下五大核心架构目标：

1. **领域松耦合与低技术绑定**：将业务拆分为边界清晰的独立微服务，服务间通过标准化 HTTP/REST 接口与 Redis 异步事件队列通信，确保单个微服务的实现语言或框架可独立替换，降低长期演进耦合度。
2. **不可变基础设施与极简容器化**：通过多阶段 Docker 构建与声明式 Kubernetes YAML 清单统一描述应用、数据与观测基础设施，消除环境差异，最大化压缩镜像体积以提升弹性扩容拉取速度。
3. **高可用与按需弹性伸缩**：全部无状态业务服务采用多副本部署与健康探针自愈机制，为核心预约服务配置基于真实 CPU 利用率的 HPA 自动扩缩容策略，以有限云主机成本平稳应对突发高峰。
4. **端到端自动化交付（CI/CD）**：构建“代码推送 → 静态检查与编译验证 → 多架构镜像构建推送 → 生产集群滚动无损发布”全自动流水线，保证发布期间服务零中断（`maxUnavailable: 0`）。
5. **指标与日志双维度可观测性**：践行“Metrics + Logs”云原生可观测性实践，将宿主机资源、微服务黄金指标（QPS、延迟、错误率）、业务指标（缓存命中率、事件队列长度）与容器结构化 JSON 日志统一接入可视化大屏，做到系统运行状态全透明。

### 1.3 架构技术选型与权衡分析

作为云原生架构师，技术选型不能盲目堆砌重型组件，而必须在**生产级能力完备性**与**单节点云主机资源预算（2 核 4 GiB ECS）**之间做出严谨的工程权衡。表 1-1 总结了本平台各核心技术层的选型对比与决策依据。

**表 1-1 CampusSpace 平台核心技术栈选型权衡对比**

| 技术维度 | 最终选型 | 备选方案 | 核心选型依据（架构师权衡视角） |
| :--- | :--- | :--- | :--- |
| **容器编排引擎** | **K3s `v1.37.4+k3s1`** | 标准 kubeadm K8s | K3s 为 CNCF 认证轻量级 Kubernetes 发行版[2]，将控制面打包为单二进制进程并以 SQLite 替代重型 etcd，内存开销降低约 50%，内置 containerd、Traefik、CoreDNS、Metrics Server 与 Local-Path Storage，完美适配轻量化云节点与未来边缘节点延伸。 |
| **微服务开发语言** | **Go 1.23** | Java Spring Boot / Python FastAPI | Go 支持静态编译为单一无依赖二进制文件，配合 `alpine:3.20` 基础镜像体积不足 8 MB，单 Pod 稳态内存仅 4~10 MiB（不足 JVM 常驻堆的 1/25），冷启动毫秒级，极为契合 HPA 快速扩容与高密度容器编排。 |
| **入口网关与路由** | **Traefik Ingress** | Nginx Ingress / Envoy | K3s 原生集成 Traefik v2/v3，支持标准 `networking.k8s.io/v1` Ingress 规则动态热加载，零额外部署开销即可实现基于路径前缀的 L7 路由分发与负载均衡。 |
| **持久化与缓存队列** | **MySQL 8.0 + Redis 7** | PostgreSQL + RabbitMQ | MySQL InnoDB 引擎提供成熟的行级锁与 ACID 事务防超卖能力；Redis 7 同时胜任旁路缓存（Cache-Aside）、JWT 注销黑名单与 `LPUSH/BRPOP` 轻量级异步消息队列，免除独立部署重型 MQ 带来的数百 MiB 内存开销。 |
| **可观测性栈** | **Prometheus + Loki + Promtail + Grafana** | EFK / ELK + Zabbix | 传统 Elasticsearch 单节点即需 1~2 GiB 内存；Loki 仅对标签元数据建索引而不对日志全文建倒排索引[3]，配合 `GOMEMLIMIT` 软限制，整套观测栈常驻内存仅约 311 MiB，实现了轻量级的指标与日志一体化观测。 |
| **CI/CD 交付链路** | **GitHub Actions + GHCR** | 自建 Jenkins + Harbor | 将编译构建与镜像存储完全卸载至云端托管平台，不在生产 ECS 上运行高耗能构建任务，避免 CI 峰值抢占线上业务 CPU/内存，同时免费获得不可变 SHA 镜像托管与安全凭据隔离。 |

---

## 2. 系统概要设计

### 2.1 系统整体云原生架构设计

CampusSpace 平台遵循“分层解耦、控制面与数据面分离、可观测内建”的云原生架构设计原则，在单台阿里云广州 ECS 节点（2C4G，Ubuntu 22.04.5 LTS，公网 IP `8.163.119.43`）之上构建了完整的生产级 K3s 微服务运行底座，并由云端 GitHub Actions 与 GHCR 驱动持续交付。系统总体架构如图 2-1 所示。

<div align="center">
  <img src="./assets/01_architecture.png" alt="CampusSpace 云原生微服务平台总体架构图" width="96%">
  <br>
  <b>图 2-1 CampusSpace 基于 K3s + CI/CD + 可观测性栈的云原生微服务平台总体架构图</b>
  <br>
  <sub>注：自绘架构图，完整展示外部流量接入、CI/CD 交付流水线、K3s 控制面、业务微服务层、数据基础设施层与可观测性栈之间的交互路径。</sub>
</div>

整体架构划分为六大逻辑层次，并由四条清晰的运行与控制流贯通：

1. **外部访问与压测层（Client & Load Gen）**：支持学生与管理员通过浏览器访问 Web 门户及 Grafana 监控大屏，同时支持使用自研 Python 压测脚本（`stress.py`）与 k6 脚本发起高并发读压测与计算压测，用于实测缓存命中率、负载均衡及 HPA 弹性伸缩表现。
2. **CI/CD 自动化构建与持续交付流水线（Cloud DevOps）**：开发者向 GitHub `main` 分支提交代码后，自动触发静态检查与编译验证、四路矩阵并行多阶段 Docker 镜像构建并推送至 GHCR（附带不可变 Git Commit SHA 标签），随后通过专用部署密钥安全触发生产 K3s 集群执行串行镜像预拉取与零中断滚动更新。
3. **流量网关与 K3s 控制面（`kube-system`）**：公网 80 端口请求统一由 `svclb-traefik` 转发至 Traefik Ingress 控制器，依据路径前缀精准路由至对应命名空间的 ClusterIP Service；K3s 单二进制引擎内置 API Server、Scheduler、Controller Manager、CoreDNS 与 Metrics Server，持续驱动集群状态向声明式期望收敛。
4. **微服务业务层（`app-prod`）**：包含 `web`、`auth-svc`、`core-svc`、`worker-svc` 四个无状态工作负载，均配置双副本起始、存活/就绪探针及 `maxUnavailable: 0` 滚动更新策略；其中 `core-svc` 挂载 HPA v2 控制器，实现 2~6 副本按需自动伸缩。
5. **有状态数据与中间件层（`data-infra`）**：由 MySQL 8.0 StatefulSet 与 Redis 7 Deployment 组成，分别绑定 `local-path` StorageClass 自动制备的持久化卷（PVC），保障容器重建或节点重启后业务数据不丢失，并配置每日定时逻辑备份 CronJob。
6. **可观测性栈（`observability`）**：由 Node Exporter DaemonSet、Prometheus、Loki、Promtail DaemonSet 与 Grafana 构成。Prometheus 周期性拉取宿主机与微服务 `/metrics` 时序指标，Promtail 实时采集容器标准输出 JSON 日志推送至 Loki，最终由 Grafana 统一聚合为 9 面板实时运维大屏，通过 `/grafana` 子路径对外暴露。

### 2.2 领域边界与微服务拆分设计

系统按照单一职责与高内聚低耦合原则，将校园自习室与场地预约业务拆分为四个独立部署的微服务单元，各服务职责边界、通信方式与资源规格如表 2-1 所示。需要强调的是，由于服务间仅通过标准的 JSON/HTTP 协议与 Redis 队列进行契约交互，任意后端微服务均可无缝替换为 Java、Python 或 Node.js 实现，而无需改动网关、前端或其余微服务，充分体现了云原生架构的“技术栈解耦”优势。

**表 2-1 CampusSpace 业务微服务拆分与资源配置明细**

| 服务名称 | 技术栈 | 监听端口 | 副本策略 | CPU Request/Limit | 内存 Request/Limit | 核心领域职责 |
| :--- | :--- | :---: | :---: | :---: | :---: | :--- |
| **`web`** | Nginx Alpine + 原生 SPA | `80` | `replicas: 2` | `10m / 100m` | `16Mi / 48Mi` | 提供零外部 CDN 依赖的响应式前端界面，内置预约面板、个人通知中心与“云原生集群看板”实时探测工具。 |
| **`auth-svc`** | Go 1.23 (`net/http`) | `8001` | `replicas: 2` | `20m / 200m` | `24Mi / 96Mi` | 负责学号注册、加盐摘要校验、HS256 JWT 签发与鉴权解析，以及基于 Redis TTL 的主动退出令牌黑名单管理。 |
| **`core-svc`** | Go 1.23 (`net/http`) | `8002` | **HPA `2 → 6`** | `40m / 300m` | `24Mi / 128Mi` | 负责自习室/场地余量查询（20s Redis 旁路缓存）、事务级防超卖预约创建/取消、异步事件入队及可控计算压测接口。 |
| **`worker-svc`** | Go 1.23 后台协程 + HTTP | `8003` | `replicas: 2` | `15m / 150m` | `20Mi / 96Mi` | 阻塞消费 Redis `campus:events` 队列，将预约确认/取消通知异步持久化至 MySQL，记录处理 Pod 名称并暴露统计接口。 |

### 2.3 Kubernetes 命名空间隔离与网络拓扑

为实现生产业务、核心数据与监控组件的权限隔离与资源清晰治理，平台在 K3s 集群中规划了四个逻辑命名空间：

- **`app-prod`**：运行全部面向终端用户的无状态微服务与 HPA 资源，服务间及跨命名空间访问完全依赖 CoreDNS 域名解析（如 `mysql.data-infra.svc.cluster.local:3306`、`redis.data-infra.svc.cluster.local:6379`），彻底消除硬编码 IP。
- **`data-infra`**：集中托管 MySQL 8.0 StatefulSet（配 Headless Service `clusterIP: None` 提供稳定网络标识 `mysql-0`）、Redis 7 及定时备份 CronJob，对外不暴露任何 Ingress 或 NodePort，仅允许集群内 Pod 访问，收敛数据面攻击面。
- **`observability`**：部署监控与日志五件套，通过最小权限 RBAC（`ClusterRole` 仅授予 `get/list/watch` 只读权限）实现跨命名空间自动发现业务 Pod 指标与容器日志。
- **`kube-system`**：承载 K3s 控制面组件、Traefik 网关、CoreDNS、Metrics Server 与 Local-Path Provisioner。

在入口流量调度层面，Traefik Ingress 依据表 2-2 定义的七层路由规则完成统一分发，并借助 ClusterIP Service 底层的 kube-proxy/iptables 规则将流量轮询负载均衡至后端健康 Pod。

**表 2-2 Traefik L7 Ingress 统一路由规划**

| Ingress 对象 | 所属命名空间 | 匹配路径（`Prefix`） | 目标 Service | 目标端口 | 功能说明 |
| :--- | :--- | :--- | :--- | :---: | :--- |
| `campus-ingress` | `app-prod` | `/api/auth` | `auth-svc` | `8001` | 注册、登录、身份校验与登出接口 |
| `campus-ingress` | `app-prod` | `/api/core` | `core-svc` | `8002` | 场地查询、预约创建/取消、平台统计与压测接口 |
| `campus-ingress` | `app-prod` | `/api/worker` | `worker-svc` | `8003` | 异步通知列表查询与队列消费统计接口 |
| `campus-ingress` | `app-prod` | `/` | `web` | `80` | 前端单页应用静态资源入口 |
| `grafana-ingress` | `observability` | `/grafana` | `grafana` | `3000` | 云原生可观测性监控大屏子路径入口 |

### 2.4 数据存储与一致性架构

针对云原生环境中“容器无状态、数据有状态”的核心矛盾，平台设计了双层存储协同机制：
1. **强一致持久层（MySQL 8.0 StatefulSet）**：通过 `volumeClaimTemplates` 声明 2 GiB `ReadWriteOnce` 持久卷挂载至 `/var/lib/mysql`，确保 Pod 调度重启后 InnoDB 数据文件完整保留；同时针对 2C4G 资源环境精细化调优 MySQL 启动参数（`--innodb-buffer-pool-size=48M`、`--performance-schema=OFF`、`--max-connections=40`），在保障 ACID 事务吞吐的同时将数据库常驻内存稳定控制在 134 MiB 左右。
2. **高性能缓存与事件队列层（Redis 7）**：挂载 512 MiB `local-path` PVC 开启 AOF 持久化（`--appendonly yes`），设置内存上限 `--maxmemory 96mb` 与 `--maxmemory-policy allkeys-lru` 淘汰策略，防止缓存膨胀触发 OOM。写操作严格遵循“先更新 MySQL 事务提交 → 再精准失效 Redis 缓存 → 异步 `LPUSH` 通知事件”顺序，兼顾高并发读性能与最终一致性。

---

## 3. 系统详细设计

### 3.1 数据库表结构设计

系统启动时由公共包 `services/internal/db/db.go` 中的 `EnsureSchema()` 函数自动执行幂等建表与初始化种子数据写入（内置测试学生账号 `20230001`、管理员账号 `admin` 以及覆盖图书馆、公共教学楼 C1、B2 学院楼和学生活动中心的 8 处校园场地共 144 个可预约席位）。核心数据模型包含四张 InnoDB 业务表，表结构及关键索引设计如表 3-1 所示。

**表 3-1 CampusSpace 核心数据库表结构与索引设计**

| 表名 | 核心字段 | 主键与关键索引 | 设计说明 |
| :--- | :--- | :--- | :--- |
| **`users`** | `id`, `username`, `display_name`, `role`, `password_hash`, `created_at` | `PRIMARY KEY (id)`<br>`UNIQUE (username)` | 存储师生账号信息；`password_hash` 采用环境变量注入盐值后的 SHA-256 十六进制摘要，避免明文落库。 |
| **`spaces`** | `id`, `code`, `name`, `building`, `category`, `capacity`, `facilities`, `status` | `PRIMARY KEY (id)`<br>`UNIQUE (code)` | 维护 8 类校园自习室/研讨室/实验室/静音舱基础信息与总席位容量（`capacity`）。 |
| **`reservations`** | `id`, `user_id`, `username`, `space_id`, `space_name`, `reserve_date`, `time_slot`, `purpose`, `status`, `created_at` | `PRIMARY KEY (id)`<br>`INDEX idx_space_date_slot (space_id, reserve_date, time_slot, status)`<br>`INDEX idx_user_id (user_id)` | 记录预约流水；复合索引 `idx_space_date_slot` 支撑余量聚合统计与高并发防超卖校验的索引覆盖扫描。 |
| **`notifications`** | `id`, `user_id`, `username`, `event_type`, `message`, `handled_by_pod`, `created_at` | `PRIMARY KEY (id)`<br>`INDEX idx_notify_user (user_id, created_at)` | 持久化 `worker-svc` 异步消费生成的预约确认/取消通知；`handled_by_pod` 字段用于追踪实际执行消费的容器实例。 |

### 3.2 认证鉴权微服务（`auth-svc`）详细实现

`auth-svc`（源码路径 `services/cmd/auth-svc/main.go`）采用无状态 JWT（JSON Web Token）认证架构，确保在 K3s 多副本部署下任意 Pod 均可独立校验用户身份而无需维护本地会话粘性：

1. **账号注册与登录（`POST /api/auth/register`、`POST /api/auth/login`）**：校验学号长度与口令规则，使用 `SHA256(PASSWORD_SALT + ":" + rawPassword)` 校验凭据，通过后使用 `github.com/golang-jwt/jwt/v5` 库以 HS256 算法签发有效期为 24 小时的令牌，载荷包含 `uid`、`username`、`display_name` 与 `role` 字段。
2. **令牌解析与主动失效黑名单（`GET /api/auth/me`、`POST /api/auth/logout`）**：传统无状态 JWT 的固有缺陷是签发后在过期前难以主动吊销。针对该问题，本服务在用户退出登录时计算令牌剩余生命周期 `ttl = time.Until(claims.ExpiresAt.Time)`，并将键 `jwt:blacklist:<token>` 写入 Redis 并设置自动过期；`auth-svc` 与 `core-svc` 在每次鉴权时优先执行 `EXISTS` 校验，在保持极低开销的同时实现了令牌的即时吊销。

### 3.3 核心预约微服务（`core-svc`）详细实现

`core-svc`（源码路径 `services/cmd/core-svc/main.go`）是平台吞吐最高、并发控制最严密的核心微服务，实现了三大关键技术机制：

#### （1）Cache-Aside 旁路缓存与精准失效

在 `GET /api/core/spaces` 接口中，服务依据查询参数拼接缓存键 `spaces:<date>:<slot>:<category>`。请求到达时优先读取 Redis：若命中则递增 Prometheus 指标 `campus_cache_hits_total` 并直接返回 `cache: "HIT"`；若未命中则递增 `campus_cache_misses_total`，执行 `spaces LEFT JOIN reservations` 统计实时剩余席位后以 **20 秒 TTL** 回填 Redis。当用户成功创建或取消预约时，调用 `invalidateSpaceCache()` 通过 `SCAN` 遍历并精确删除该日期与时段下的全部筛选维度缓存键（`spaces:<date>:<slot>:*`），防止脏读。

#### （2）MySQL 行级悲观锁事务防超卖

为彻底杜绝多用户同时抢占最后一个自习席位引发的超卖问题，`POST /api/core/reservations` 采用 MySQL InnoDB 显式事务与 `SELECT ... FOR UPDATE` 行级排他锁串行化同一场地的并发写入，核心实现如下：

```go
tx, err := s.mysql.BeginTx(r.Context(), nil)
if err != nil { /* 返回 500 */ }
defer tx.Rollback()

// 1. 对目标场地记录加 InnoDB 行级排他锁，串行化同一场地的并发预约请求
var spaceName string
var capacity int
if err := tx.QueryRowContext(r.Context(),
    `SELECT name, capacity FROM spaces WHERE id = ? FOR UPDATE`, req.SpaceID,
).Scan(&spaceName, &capacity); err != nil {
    obs.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "目标场地不存在"})
    return
}

// 2. 校验同一用户是否重复预约同一时段场地
var dup int
_ = tx.QueryRowContext(r.Context(),
    `SELECT COUNT(*) FROM reservations WHERE user_id = ? AND space_id = ?
     AND reserve_date = ? AND time_slot = ? AND status = 'confirmed'`,
    claims.UserID, req.SpaceID, req.ReserveDate, req.TimeSlot,
).Scan(&dup)
if dup > 0 {
    obs.WriteJSON(w, http.StatusConflict, map[string]string{"error": "您已预约该时段此场地，请勿重复提交"})
    return
}

// 3. 校验已确认人数是否达到场地总容量上限（防超卖核心闸门）
var booked int
_ = tx.QueryRowContext(r.Context(),
    `SELECT COUNT(*) FROM reservations WHERE space_id = ?
     AND reserve_date = ? AND time_slot = ? AND status = 'confirmed'`,
    req.SpaceID, req.ReserveDate, req.TimeSlot,
).Scan(&booked)
if booked >= capacity {
    obs.WriteJSON(w, http.StatusConflict, map[string]string{"error": "该时段名额已满"})
    return
}

// 4. 写入预约记录并提交事务，随后失效缓存并投递异步事件
res, err := tx.ExecContext(r.Context(), `INSERT INTO reservations (...) VALUES (...)`, ...)
if err := tx.Commit(); err != nil { /* 返回 500 */ }
s.invalidateSpaceCache(r.Context(), req.ReserveDate, req.TimeSlot)
s.publishEvent(r.Context(), map[string]any{"event_type": "reservation_created", ...})
```

#### （3）可控计算负载压测接口（HPA 弹性验证）

为便于在压力测试与生产验收中稳定复现 CPU 密集型流量洪峰并验证 K3s HPA 弹性扩容机制，`core-svc` 提供了受限参数接口 `GET /api/core/stress?rounds=N`（内置安全上限 `150,000` 次连续 SHA-256 迭代哈希运算），既能快速将单 Pod CPU 利用率推高至 50% Request 阈值以上，又防止恶意参数拖垮宿主机。

### 3.4 异步通知微服务（`worker-svc`）详细实现

`worker-svc`（源码路径 `services/cmd/worker-svc/main.go`）用于承接非实时核心链路，实现预约主流程的“异步削峰填谷”。服务启动时派生独立后台 Goroutine 循环执行 `s.rdb.BRPop(ctx, 5*time.Second, "campus:events")` 阻塞拉取队列事件：

- 当队列存在 `reservation_created` 或 `reservation_canceled` 事件时，两个 `worker-svc` Pod 副本以**竞争消费者模式（Competing Consumers）**自动分担消费任务，确保每条消息仅被单一副本处理一次。
- 消费者格式化可读通知文案后写入 MySQL `notifications` 表，并显式记录当前 Pod 主机名（`handled_by_pod`），前端“我的预约与通知”页面可直观展示不同副本协同消费的效果。
- 每完成一次消费，同步更新 Prometheus 指标 `campus_worker_events_processed_total{event_type}` 与队列积压仪表盘指标 `campus_worker_queue_length`，并输出结构化 JSON 日志供 Loki 检索。

### 3.5 前端单页应用与“云原生集群看板”设计

前端应用（`services/web/`）刻意摒弃重型构建工具与外部公网 CDN 依赖，采用原生 HTML5、现代 CSS3（支持浅色/深色主题自适应及原生 `<dialog>` 模态框）与零依赖 ES6 JavaScript 构建，最终通过 `nginx:1.27-alpine` 静态托管，具备公网弱网环境毫秒级首屏加载能力。除“自习室与场地预约”和“我的预约与通知”两大业务视图外，前端专门设计了面向集群运维观测与弹性验证的**“云原生集群看板”**模块：

- **多副本负载均衡实测器**：一键并发发送 12 次健康探测请求，解析响应头 `X-Pod-Name` 并实时绘制各后端 Pod 副本的命中次数与流量占比进度条。
- **全链路微服务健康矩阵**：同步探测 `auth-svc`、`core-svc`、`worker-svc` 健康端点，展示当前响应 Pod 实例与往返毫秒延迟。
- **监控直达与一键负载波动触发**：内置 `/grafana` 监控大屏跳转入口与 20 次计算压测按钮，可在 10 秒内直观触发并联动观测 Grafana 监控大屏上的 QPS 与 CPU 实时波动。

### 3.6 可观测性埋点与轻量化监控栈设计

为实现全链路可观测，平台构建了公共观测中间件 `services/internal/obs/obs.go`，所有 Go 微服务路由均经由 `obs.Instrument(service, routeLabel, handler)` 统一包裹，在单次 HTTP 请求处理中自动完成四项能力：

1. **响应溯源头注入**：向每个 HTTP 响应自动附加 `X-Pod-Name`（容器主机名）与 `X-Service-Name`，为负载均衡验证与故障定位提供直接证据。
2. **RED 黄金指标采集**：自动维护 Prometheus 计数器 `http_requests_total{service,method,path,status}` 与延迟直方图 `http_request_duration_seconds`（涵盖 `5ms ~ 2.5s` 九档桶边界，用于计算 P95/P99 分位延迟）。
3. **结构化 JSON 日志输出**：所有业务与请求日志均以单行 JSON 格式（含 `ts`、`level`、`service`、`pod`、`method`、`route`、`status`、`latency_ms`）写入 `stdout`，符合十二要素应用（Twelve-Factor App）规范[4]。
4. **声明式自动发现与代码化大屏**：在 Deployment Pod 模板中声明 `prometheus.io/scrape: "true"` 注解，Prometheus 通过 Kubernetes Service Discovery 自动发现新增与扩容的 Pod，无需手动修改配置；Grafana 通过 ConfigMap 挂载 `datasources.yaml`、`dashboards.yaml` 与包含 9 个核心面板的 `campus-space-overview.json`，实现监控大屏的“基础设施即代码（IaC）”开箱即用。

---

## 4. 系统部署与实测验证

### 4.1 生产环境配置与云资源成本治理

平台真实部署于阿里云华南 1（广州）地域公有云服务器，硬件与操作系统基线配置如表 4-1 所示。在云资源选型与成本控制上，初期曾尝试于 2 核 2 GiB 实例运行完整 K3s 与可观测性栈，压测中观测到全栈工作集超过 1.7 GiB 物理内存并引发 Swap 抖动（详述见 4.7 节）；随后依托阿里云高校学生 300 元代金券的按量付费抵扣规则，将实例原地平滑变配为 **2 核 4 GiB（`ecs.e-c1m2.large`，约 0.254 元/小时，连续运行 10 天仅消耗约 61 元代金券额度）**，在保障 100% 稳定运行的同时将实验成本控制在学生免费额度之内。安全组层面遵循最小权限暴露原则，仅向公网放行 `TCP 22`（SSH 密钥登录，禁用口令）、`TCP 80`（HTTP 入口）与 `TCP 443`（HTTPS 预留），MySQL `3306`、Redis `6379`、Prometheus `9090` 与 Loki `3100` 均严格隔离在集群内部网络。

**表 4-1 阿里云 ECS 生产环境与基础软件基线**

| 配置维度 | 生产环境参数 | 说明 |
| :--- | :--- | :--- |
| **云厂商与地域** | 阿里云 ECS · 华南 1（广州） | 贴近深圳高校师生访问，公网往返延迟低于 15 ms |
| **实例规格与公网 IP** | `ecs.e-c1m2.large`（2 vCPU · 4 GiB RAM）· `8.163.119.43` | 配合 3 GiB `/swapfile`（`vm.swappiness=5`）作为极端峰值兜底 |
| **操作系统与内核** | Ubuntu 22.04.5 LTS · Linux `5.15.0-204-generic (amd64)` | 长期支持版本，原生支持 cgroups v2 与容器隔离特性 |
| **K3s 与容器运行时** | `v1.37.4+k3s1` · `containerd://2.3.8-k3s1` | 配置 `/etc/rancher/k3s/registries.yaml` 加速 Docker Hub 镜像拉取 |
| **代码仓库与镜像库** | GitHub (`Shirodora233/campus-space`) · GHCR (`ghcr.io`) | 公开开源仓库，CI 自动构建推送不可变 SHA 镜像 |

### 4.2 线上访问地址与集群运行总览

系统已完整部署并稳定对外提供服务，外部用户可通过以下公网地址直接在线访问系统业务功能与实时监控大屏：

- **CampusSpace Web 业务门户**：`http://8.163.119.43/`（内置测试学生账号：`20230001` / 密码：`123456`，点击登录弹窗“一键填入”即可体验完整预约与异步通知流程）
- **Grafana 云原生实时监控大屏**：`http://8.163.119.43/grafana/`（已开启匿名只读 `Viewer` 模式，免登录即可直接查看全部 9 块 Prometheus 与 Loki 实时监控面板）
- **GitHub 项目源码与 CI/CD 流水线记录**：`https://github.com/Shirodora233/campus-space`

截至报告撰写时，集群内 `app-prod`（8 个业务 Pod）、`data-infra`（MySQL 8.0 + Redis 7 + 定时备份 Job）、`observability`（5 个观测组件）及 `kube-system` 共计 19 个运行态 Pod 已连续稳定运行超过 **36 小时零异常重启**，宿主机物理内存占用 **1.5 GiB / 3.5 GiB**，Swap 占用为 **0.0 KiB**。生产集群实时命令行快照如图 4-1 所示。

<div align="center">
  <img src="./assets/08_k3s_cluster_terminal.png" alt="K3s 生产集群 Pod、HPA、PVC、Ingress 及内存运行状态" width="96%">
  <br>
  <b>图 4-1 阿里云 ECS 生产环境 K3s 集群实时运行状态（kubectl get pods/hpa/pvc/ingress 与 free -h）</b>
  <br>
  <sub>注：采集自生产节点 8.163.119.43，可见全部业务与可观测 Pod 均处于 1/1 Running 状态，定时备份任务 Completed，Swap 使用量为 0.0 KiB。</sub>
</div>

登录公网门户 `http://8.163.119.43/` 后，前端实时展示 8 处校园开放场地与 144 个可预约席位，并在顶部指标栏透明呈现当前响应的 `core-svc` Pod 实例名与 Redis 缓存命中状态（首次查询显示 `MISS` 并随即回填缓存，后续 20 秒内全部返回 `HIT`，见图 4-2）；切换至“云原生集群看板”页签并触发 12 次连续负载均衡探测，界面清晰展示双副本 `core-svc-7bc486ddb9-4gglh` 与 `core-svc-7bc486ddb9-46d84` 精准各承接 **6 / 12 次（50% / 50%）** 流量，且三大微服务健康检查均返回正常状态与毫秒级延迟（图 4-3）。

<div align="center">
  <img src="./assets/02_webapp_booking.png" alt="CampusSpace 公网 Web 预约门户界面" width="94%">
  <br>
  <b>图 4-2 CampusSpace 线上自习室与场地预约门户实景截图（http://8.163.119.43/）</b>
  <br>
  <sub>注：测试账号 20230001 登录后实测截图，顶部指标卡实时回显响应 Pod（core-svc-7bc486ddb9-46d84）及缓存状态。</sub>
</div>

<div align="center">
  <img src="./assets/03_webapp_cluster_lb.png" alt="CampusSpace 云原生集群看板负载均衡实测界面" width="94%">
  <br>
  <b>图 4-3 CampusSpace 云原生集群看板——双副本 50%/50% 负载均衡与微服务健康探测实测</b>
  <br>
  <sub>注：通过读取响应头 X-Pod-Name 统计 12 次连续请求的 Pod 分布，验证 Traefik + ClusterIP 轮询转发与全链路健康状态。</sub>
</div>

### 4.3 多阶段容器构建与镜像极致瘦身

为了加快 CI/CD 镜像推送速度以及 HPA 扩容时的冷启动效率，平台为三个 Go 微服务编写了统一参数化的多阶段构建文件（`services/Dockerfile`）。构建阶段基于 `golang:1.23-alpine` 开启 `CGO_ENABLED=0` 与 `-trimpath -ldflags="-s -w"` 去除符号表和调试信息，仅将静态编译产物拷贝至极简 `alpine:3.20` 运行镜像，并创建非特权用户（UID `10001`）执行进程以落实容器最小权限安全最佳实践：

```dockerfile
FROM golang:1.23-alpine AS builder
ARG SERVICE=core-svc
ENV CGO_ENABLED=0 GOOS=linux GOARCH=amd64
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN go mod tidy && go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/${SERVICE}

FROM alpine:3.20 AS runtime
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 appuser
ENV TZ=Asia/Shanghai
WORKDIR /app
COPY --from=builder /out/app /app/app
USER appuser
ENTRYPOINT ["/app/app"]
```

通过 `crictl images` 与 `kubectl top pods -A` 对生产集群镜像体积与稳态运行内存进行实测统计，结果如表 4-2 与图 4-4 所示。三个 Go 微服务运行镜像体积均压缩至 **7.76~7.79 MB**，相比约 850 MB 的构建基准镜像缩减 **99.1%**；单业务 Pod 稳态内存仅占用 **3~10 MiB**，全部 8 个业务 Pod 总内存开销仅 56 MiB，充分释放了节点资源空间。

**表 4-2 生产集群容器镜像体积压缩与稳态内存占用实测（`crictl images` / `kubectl top`）**

| 组件 / 命名空间 | 镜像地址与版本 | 实测镜像体积 | 相对基准降幅 | 稳态单 Pod 内存占用 |
| :--- | :--- | :---: | :---: | :---: |
| 构建基准（对比参考） | `golang:1.23-alpine` | ~850 MB | — | — |
| `auth-svc` (`app-prod`) | `ghcr.io/.../auth-svc:<sha>` | **7.78 MB** | **-99.1%** | 7 MiB × 2 |
| `core-svc` (`app-prod`) | `ghcr.io/.../core-svc:<sha>` | **7.79 MB** | **-99.1%** | 7~10 MiB × 2 |
| `worker-svc` (`app-prod`) | `ghcr.io/.../worker-svc:<sha>` | **7.76 MB** | **-99.1%** | 8~9 MiB × 2 |
| `web` (`app-prod`) | `ghcr.io/.../web:<sha>` | **21.0 MB** | **-97.5%** | 3~5 MiB × 2 |
| `mysql-0` (`data-infra`) | `docker.io/library/mysql:8.0` | 234 MB | — | 134 MiB |
| `redis` (`data-infra`) | `docker.io/library/redis:7-alpine` | 16.4 MB | — | 11 MiB |
| `observability` 五件套 | Prometheus / Loki / Promtail / Grafana / Node Exporter | 364.1 MB（合计） | — | 311 MiB（合计） |

<div align="center">
  <img src="./assets/07_chart_image_memory.png" alt="多阶段镜像体积压缩与 2C4G 全栈稳态内存分布图" width="96%">
  <br>
  <b>图 4-4 多阶段构建镜像极致瘦身效果（左）与 2C4G ECS 全栈稳态内存分布实测（右）</b>
  <br>
  <sub>注：数据采集自生产节点 crictl images 与 kubectl top pods -A，全栈稳态总用内存 1.5/3.5 GiB，Swap 持续保持 0 B。</sub>
</div>

### 4.4 声明式 K3s 编排与数据自动备份落地

集群全部资源通过 `deploy/k3s/` 目录下 6 份声明式 YAML 清单（`00-namespaces.yaml` 至 `30-observability.yaml`）进行版本化管理。在数据可靠性保障方面，除为 MySQL（2 GiB）和 Redis（512 MiB）绑定 `local-path` 持久化卷外，平台在 `10-mysql.yaml` 中定义了 `mysql-daily-backup` CronJob（`schedule: "0 3 * * *"`），每日凌晨 03:00 自动启动临时备份容器执行 `mysqldump | gzip` 并将压缩归档持久化至宿主机 `/var/backups/campus-mysql/`。生产环境实测已连续自动完成两轮定时备份（`mysql-daily-backup-29964660-6nqb5` 与 `mysql-daily-backup-29966100-sbhzm` 均处于 `Completed` 状态），在宿主机成功生成 `campus_space_2026-12-21_1900.sql.gz`（2.2 KB）与 `campus_space_2026-12-22_1900.sql.gz`（2.2 KB）两份完好快照，验证了灾备机制的真实可用性。

在应用弹性与发布可靠性层面，所有业务 Deployment 均配置 `rollingUpdate: { maxSurge: 1, maxUnavailable: 0 }` 与 `readinessProbe` 就绪探针，确保新版本容器完全通过 `/healthz` 数据库连通性校验后才承接流量并下线旧 Pod；同时为 `core-svc` 配置了 `autoscaling/v2` HPA 策略：当 Pod 平均 CPU 利用率超过 `50%`（以 `40m` Request 为基准）时，按每 15 秒最多扩容 2 个 Pod 的步长快速横向扩展至上限 **6 副本**，负载回落后经 60 秒冷却稳定窗口按每 30 秒缩容 1 个 Pod 平滑回收资源，避免副本数频繁震荡（Flapping）。

### 4.5 GitHub Actions 端到端 CI/CD 流水线部署

平台在 `.github/workflows/ci-cd.yml` 中构建了三阶段全自动交付流水线，每次推送至 `main` 分支即自动执行：

1. **阶段一：`Go Vet & Build Check`**（耗时约 28 秒）：自动拉取 Go 1.23 环境，执行 `go vet ./...` 静态代码缺陷检查，并试编译 `auth-svc`、`core-svc`、`worker-svc` 三个二进制文件，提前拦截语法与类型隐患。
2. **阶段二：`Multi-Stage Docker Build & Push (GHCR)`**（四路矩阵并行，耗时约 26 秒~1 分 20 秒）：借助 Docker Buildx 与 GitHub Actions 缓存层（`type=gha,mode=max`）并行构建 4 个服务镜像，推送至 GHCR 并同时打上不可变标签 `:${GITHUB_SHA}` 与 `:latest`。
3. **阶段三：`Rolling Update on K3s Cluster`**（耗时约 4 分 16 秒）：通过存入 GitHub Encrypted Secrets 的专用 `ed25519` 部署私钥（`ECS_SSH_KEY`，与个人运维密钥物理隔离）安全连接 ECS，先串行带超时重试执行 `crictl pull` 预拉取新版本 SHA 镜像，再执行 `kubectl -n app-prod set image` 更新全部 4 个 Deployment，并阻塞等待 `kubectl rollout status --timeout=120s` 全部确认就绪。

流水线 Run `#50829594364`（提交 `868a5e5`）在总耗时 **6 分 30 秒** 内全部 6 个 Job 绿色通过并完成零中断滚动升级，实测截图如图 4-5 所示。

<div align="center">
  <img src="./assets/05_github_actions_cicd.png" alt="GitHub Actions 端到端 CI/CD 绿色流水线截图" width="94%">
  <br>
  <b>图 4-5 GitHub Actions 端到端 CI/CD 流水线运行实景（Run #50829594364 全绿通过）</b>
  <br>
  <sub>注：采集自公开仓库 https://github.com/Shirodora233/campus-space/actions/runs/50829594364，清晰展示三阶段依赖拓扑与 4 路并行构建。</sub>
</div>

### 4.6 性能压测、HPA 弹性伸缩与可观测性实测验证

为量化验证云原生架构在真实公网高并发场景下的缓存加速、负载均衡与弹性扩容能力，本文基于自研压测工具 `loadtest/stress.py` 对线上环境 `http://8.163.119.43` 开展了两组对照压测，关键实测指标汇总如表 4-3 所示。

**表 4-3 线上生产环境并发压测与 HPA 弹性扩容实测结果汇总**

| 压测实验场景 | 压测参数与接口 | 总请求数 | 错误率 | 实测吞吐量 | 关键性能与云原生指标实测值 |
| :--- | :--- | :---: | :---: | :---: | :--- |
| **实验一：Redis 缓存与均衡验证** | 16 并发 · 15 秒<br>`GET /api/core/spaces` | **3,092** | **0.00%** | **193.0 QPS** | P50 延迟 **29.6 ms**；Redis 缓存命中率 **99.94%**（3,090 HIT / 2 MISS）；双副本流量分布 **1,546 : 1,546（50.0% / 50.0%）** |
| **实验二：HPA 弹性扩容验证** | 16 并发 · 70 秒<br>`GET /api/core/stress?rounds=45000` | **5,764** | **0.00%** | **81.2 QPS** | HPA 于 45 秒内实现 `core-svc` 自动扩容 **2 → 4 → 6 Pods**（CPU 利用率 `6% → 313% → 747%`），6 个扩容副本全部参与真实流量分摊 |

图 4-6 直观展示了上述两组实验的动态观测结果：在实验二中，持续压测启动后 `Metrics Server` 在 15 秒周期内捕捉到 CPU 利用率突破 50% 阈值，HPA 控制器随即于 `T+30s` 将 `core-svc` 扩容至 4 Pods，并于 `T+45s` 触及策略上限 6 Pods；得益于仅 7.79 MB 的超轻量镜像与 `imagePullPolicy: IfNotPresent` 策略，新增副本在数秒内完成冷启动并通过就绪探针接入流量，整个 70 秒高负载压测期间无一请求失败或超时。

<div align="center">
  <img src="./assets/06_chart_hpa_cache.png" alt="K3s HPA 弹性扩容曲线与 Redis 缓存均衡实测图" width="96%">
  <br>
  <b>图 4-6 K3s HPA 弹性扩容实测曲线（左）与 Redis 缓存加速及双副本均衡实测（右）</b>
  <br>
  <sub>注：基于生产集群 loadtest/stress.py 压测采样日志绘制，验证了 45 秒内 2→6 Pods 自动扩容与 99.94% 缓存命中率。</sub>
</div>

在可观测性验证方面，访问公网大屏 `http://8.163.119.43/grafana/`（图 4-7），9 个预置监控面板全部实时刷新并正常出数：顶部四块状态卡清晰展示 `core-svc` 实时活跃副本数、集群总 QPS、绿色高亮的 **99.8% Redis 缓存命中率**与 ECS 宿主机 CPU 使用率；中部四张时序折线图分别描绘各微服务 QPS、HPA 副本与 CPU 联动曲线、接口 P95/P99 延迟以及平稳维持在 1.8 GiB 且 Swap 为 0 的宿主机内存水位；底部 Loki 日志流面板实时汇聚 `app-prod` 命名空间下各微服务输出的 JSON 结构化容器日志，实现了“指标发现异常 → 日志精准定位具体 Pod 与接口”的完整排障闭环。

<div align="center">
  <img src="./assets/04_grafana_observability.png" alt="Grafana + Prometheus + Loki 统一可观测性大屏实景" width="96%">
  <br>
  <b>图 4-7 Grafana + Prometheus + Loki 统一云原生可观测性大屏实景（http://8.163.119.43/grafana/）</b>
  <br>
  <sub>注：涵盖 8 块 Prometheus 指标面板与 1 块 Loki 实时结构化日志流面板，所有数据源与仪表盘均由 Kubernetes ConfigMap 自动装配。</sub>
</div>

### 4.7 部署排障与云原生工程调优实录

真实的云原生上云实践并非一帆风顺。从裸机部署 K3s 到最终实现 100% 绿色 CI/CD 与全栈零重启稳态运行，期间共排查并根治了 5 类典型生产级工程问题，如表 4-4 所示。这一系列排障与调优经验构成了“云原生架构师”实践最具含金量的工程沉淀。

**表 4-4 生产环境部署排障与性能调优典型案例实录**

| 序号 | 故障现象 | 根因深度定位 | 工程解决方案与验证效果 |
| :---: | :--- | :--- | :--- |
| **1** | 国内 ECS 初始化 K3s 时 `kube-system` 镜像拉取超时 | `registry-1.docker.io` 直连超时；部分公共加速源限速至 7.7 KiB/s 或返回 403，且第三方代理拉取个人 GHCR 包挂起。 | 预置官方 K3s Airgap 镜像包（194 MB）至 `/var/lib/rancher/k3s/agent/images/`，并在 `registries.yaml` 仅对 `docker.io` 启用 `docker.m.daocloud.io`（实测 1.2 MiB/s），`ghcr.io` 走直连策略，集群秒级就绪。 |
| **2** | 初期 2C2G 节点出现 `vmstat iowait 82%` 与 `k3s TLS handshake timeout` | 完整 K3s + MySQL + Redis + 观测栈工作集约 2.0 GiB，超出 2C2G 可用物理内存（1.7 GiB）；加之 cAdvisor 代理抓取和滚动双实例触发严重 Swap 抖动。 | ① 移除高开销 cAdvisor 代理抓取，改用 Go 进程指标 `process_cpu_seconds_total`；② 为 Prometheus/Loki/Grafana 配置 `strategy: Recreate` 与 `GOMEMLIMIT` 软限制；③ 将 MySQL 缓冲池调优至 `48M` 并原地升级 ECS 至 2C4G，Swap 彻底归零。 |
| **3** | GitHub Actions 首次部署阶段（Run `#50828271488`）拉取镜像超时 | 4 个 Deployment 同时使用 `imagePullPolicy: Always` 并发跨境拉取 GHCR 镜像引发连接拥塞，且不利于 HPA 瞬时扩容。 | 改造流水线使用不可变 `${GITHUB_SHA}` 标签配合 `imagePullPolicy: IfNotPresent`，在 `set image` 前增加串行 `timeout 45 crictl pull`（3 次重试）预热步骤，后续 Run `#50829594364` 稳定 100% 通过。 |
| **4** | Grafana 底部 Loki 日志面板持续显示 `No data` | Promtail Kubernetes SD 依赖环境变量 `HOSTNAME` 匹配当前节点 Pod，而容器默认 `HOSTNAME` 为 Pod 名而非 K3s 宿主机节点名，导致目标被全部过滤。 | 在 Promtail DaemonSet 清单中通过 Downward API 显式注入 `HOSTNAME` 指向 `fieldRef.fieldPath: spec.nodeName`，更新后 Loki 立即捕获全部 `app-prod` 实时 JSON 日志流。 |
| **5** | Grafana“Redis 缓存命中率”达 `99.9%` 却显示红色告警 | Grafana Stat 面板默认阈值将 `≥80` 映射为红色（面向 CPU 高占用语义），与缓存命中率“越高越健康”的业务语义相反。 | 在 `grafana-dashboard-campus` ConfigMap 中显式声明分段色阶阈值（`0: red, 60: orange, 85: green`），重建大屏后命中率正确呈健康绿色。 |

---

## 5. 总结和未来方向

### 5.1 实践总结

本次《云计算与边缘计算》期末综合实践以“假如我是云原生架构师”为主线，从零完成了 **CampusSpace 校园自习室与场地预约平台** 的需求建模、微服务研发、多阶段容器瘦身、K3s 声明式编排、GitHub Actions 全自动 CI/CD 流水线构建、PLG 轻量化可观测性栈搭建以及阿里云真实公网部署与高并发压测验证。

回顾整个工程闭环，本实践在四个层面取得了扎实的量化成效：
- **架构解耦与轻量高效**：以 Go 1.23 构建三大无状态业务微服务，依托多阶段静态编译将运行镜像压缩 99.1% 至 7.78 MB 左右，单 Pod 内存开销不足 10 MiB，充分印证了现代云原生语言在容器密度与冷启动速度上的显著优势。
- **高并发一致性与弹性能力**：通过 MySQL `FOR UPDATE` 行锁事务守住席位不超卖底线，借助 Redis 旁路缓存取得 **99.94%** 命中率与 **193.0 QPS** 吞吐，并实测验证了 HPA 控制器在 45 秒内自动完成 `2 → 6 Pods` 扩容且零错误承接 5,764 次压测请求。
- **全自动交付与可观测闭环**：彻底消除手工运维，达成从 `git push` 到生产零中断滚动升级的自动化交付，并构建了覆盖宿主机、微服务 RED 指标、业务缓存指标与结构化容器日志的一体化 Grafana 实时大屏。
- **真实生产问题治理能力**：通过定位并解决 2C2G Swap 抖动、国内镜像拉取限速、GHCR 并发拥塞及 Promtail 节点名失配等真实故障，深刻理解了云原生架构在资源受限场景下“容量规划、内存治理与可观测先行”的核心工程哲学。

### 5.2 系统局限性与未来演进方向

受限于单台公有云节点与课程周期约束，当前平台仍存在可进一步演进的架构空间。结合《云计算与边缘计算》课程所涵盖的前沿方向，未来规划了以下五项演进路线：

1. **云边协同架构演进（K3s Agent 接入校园边缘网关）**：充分利用 K3s 原生面向边缘计算的轻量特性[2]，后续可将部署于图书馆闸机、研讨室门口的树莓派或 ARM64 边缘计算盒子作为 Worker Agent 节点通过安全隧道接入云端 K3s 控制面，实现“云端统一预约调度 + 边缘端本地人脸/刷卡离线核销签到”，真正打通云计算与边缘计算协同闭环。
2. **数据层高可用与异地容灾归档**：当前 MySQL 8.0 与 Redis 7 均为单节点部署，存在单点故障隐患；后续可演进为基于 MySQL Operator 的主从半同步复制（或接入阿里云 PolarDB 云原生共享存储数据库[5]），并将 `mysql-daily-backup` 定时备份归档自动同步至阿里云 OSS 对象存储实现跨可用区容灾。
3. **拉模式 GitOps 演进与全链路 HTTPS 安全加固**：引入轻量级 ArgoCD 将当前 SSH 推模式（Push-based CD）升级为声明式拉模式（Pull-based GitOps），消除 CI 平台持有生产主机 SSH 私钥的安全暴露面；同时结合自有域名与 `cert-manager` 自动化签发 Let's Encrypt TLS 证书，实现全站 HTTPS 加密通信。
4. **可观测性第三支柱——分布式链路追踪（Tracing）**：当前已完整覆盖 Metrics（Prometheus）与 Logs（Loki），后续可引入 OpenTelemetry SDK 与 Grafana Tempo，为跨 `web → auth-svc → core-svc → Redis/MySQL → worker-svc` 的异步请求注入统一 `TraceID`，在 Grafana 中实现指标、日志与调用链的三位一体关联下钻。
5. **混沌工程与精细化流量治理**：借助 Chaos Mesh 定期注入 Pod 随机故障与网络延迟实验，持续检验集群自愈与熔断降级韧性，并结合 Traefik 权重路由实现灰度发布（Canary Release）与流量染色能力。

---

## 6. 参考文献

[1] Cloud Native Computing Foundation. CNCF Cloud Native Definition v1.1 [EB/OL]. (2024-06-11) [2026-12-20]. https://github.com/cncf/toc/blob/main/DEFINITION.md.

[2] Rancher Labs / SUSE. K3s — Lightweight Kubernetes Documentation [EB/OL]. [2026-12-20]. https://docs.k3s.io/.

[3] Grafana Labs. Grafana Loki Architecture and Indexing Documentation [EB/OL]. [2026-12-20]. https://grafana.com/docs/loki/latest/get-started/architecture/.

[4] WIGGINS A. The Twelve-Factor App [EB/OL]. [2026-12-20]. https://12factor.net/.

[5] CAO W, LIU Z, WANG P, et al. PolarFS: an ultra-low latency and failure resilient distributed file system for shared storage cloud database [J]. Proceedings of the VLDB Endowment, 2018, 11(12): 1849-1862.

[6] BURNS B, BEDA J, HIGHTOWER K, et al. Kubernetes: Up and Running: Dive into the Future of Infrastructure [M]. 3rd ed. Sebastopol: O'Reilly Media, 2022.

[7] NEWMAN S. Building Microservices: Designing Fine-Grained Systems [M]. 2nd ed. Sebastopol: O'Reilly Media, 2021.

[8] Kubernetes Authors. Horizontal Pod Autoscaling (autoscaling/v2) Official Documentation [EB/OL]. [2026-12-20]. https://kubernetes.io/docs/tasks/run-application/horizontal-pod-autoscale/.

[9] Prometheus Authors. Prometheus Monitoring System and Time Series Database Documentation [EB/OL]. [2026-12-20]. https://prometheus.io/docs/introduction/overview/.

[10] Traefik Labs. Traefik Proxy Kubernetes Ingress Provider Documentation [EB/OL]. [2026-12-20]. https://doc.traefik.io/traefik/providers/kubernetes-ingress/.

[11] Docker Inc. Multi-stage builds — Optimize Dockerfiles for Production [EB/OL]. [2026-12-20]. https://docs.docker.com/build/building/multi-stage/.

[12] GitHub Inc. GitHub Actions and GitHub Container Registry Documentation [EB/OL]. [2026-12-20]. https://docs.github.com/en/actions.
