# HonkScope

HonkScope 是一个独立的 honk 流量监控面板。它将出站计数、连接采样、分流规则、DNS 和全局用量写入本地 SQLite。路由器重启后，面板仍能查询已采集的历史。

## 本地体验

在项目根目录运行以下命令。演示环境使用独立的模拟 API 和 Docker 数据卷。首次启动会生成约 65 分钟的流量和 90 天的模拟小时用量。

```sh
make demo
```

打开 [本机演示面板](http://127.0.0.1:13070/dashboard/)，用账号 `demo` 和密码 `demo` 登录。演示端口只绑定本机。用 `make demo-stop` 停止演示并保留模拟数据。

**排查下载峰值**

1. 从「总览」点击「下载峰值」或曲线上的某一分钟。
2. 在「流量分析」选择 `Final`，再选一个 5 秒区间。
3. 点击来源设备，查看它在该时段访问的目标。可以选择目标反查设备。
4. 比较出站读数、连接采样量和当前筛选命中量。点击「返回」逐级恢复时间范围。

## 用 Docker Compose 部署

每个实例只连接一台 honk。部署机需要能够直连 honk 的 HTTP(S) 服务。项目以 honk v0.1.0-beta.8 的 `/api/v1` 为兼容目标。前后端打包进同一个容器。生产环境不启动演示服务。

首次部署时，进入项目目录创建配置文件。

```sh
cp -n .env.example .env
chmod 600 .env
```

编辑 `.env`。使用两套独立凭据。密码含有 `$` 或 `#` 时，可以用单引号包住值。

| 变量 | 用途 |
| --- | --- |
| `HONK_URL` | honk 服务根地址，例如 `http://192.168.6.1:9090`。无需附加 `/ui/` 或 `/api/v1` |
| `HONK_USERNAME`、`HONK_PASSWORD` | 后端登录 honk 的凭据 |
| `DASHBOARD_USERNAME`、`DASHBOARD_PASSWORD` | HonkScope 管理员账号和密码 |
| `TZ` | 显示和每日汇总时区，默认 `Asia/Singapore` |
| `BIND_ADDRESS`、`PORT` | Compose 默认监听 `0.0.0.0:3070`。可改为指定内网 IP 或 `127.0.0.1` |
| `COOKIE_SECURE` | 默认 `false`。面板启用 HTTPS 时设置为 `true` |

```sh
docker compose config --quiet
docker compose up -d --build
docker compose ps
docker compose logs --tail=30 honkscope
```

访问部署机的 `/dashboard/`。如果部署在 `192.168.6.3` 且端口未改，入口为 [内网面板](http://192.168.6.3:3070/dashboard/)。打开「采集状态」，检查五个任务的成功时间和记录数。出站及连接需要两次成功采样才能显示第一笔增量。健康检查 `/healthz` 只反映面板进程是否可用。

- 容器挂载 `./data:/app/data`。升级前可先执行 `docker compose stop honkscope`，备份整个 `data` 目录，再执行 `docker compose up -d --build`。同一数据库只运行一个采集实例。
- 后端负责登录和令牌刷新。面板会话使用 HttpOnly Cookie，24 小时过期，容器重启后需要重新登录。honk 不可达或认证失败时仍能登录面板查询历史。
- HTTP 链路会明文传输凭据和数据。限制面板和 honk 的网络访问范围。两端支持 HTTPS 时分别启用。面板的反向代理只保护浏览器到面板这一段。
- 使用 Traefik 时，将 `docker-compose.yaml.example` 复制到本地覆盖文件，设置域名、入口和证书。示例使用外部网络 `traefik-net`，并通过 `!reset` 关闭宿主机端口映射。使用支持 `!reset` 的 Docker Compose。

```sh
cp -n docker-compose.yaml.example docker-compose.traefik.yaml
# 修改覆盖文件后启动
docker compose -f docker-compose.yaml -f docker-compose.traefik.yaml up -d --build
```

## 采集与保留

| 来源 | honk 接口 | 周期 |
| --- | --- | --- |
| 出站 | `runtime/outbounds` | 5 秒 |
| 活动连接 | `connections?limit=1000&detail=full` | 5 秒 |
| 分流及兜底规则 | `rules` | 30 秒 |
| DNS | `x-honk/dns/stats` | 60 秒 |
| 全局小时用量 | `x-honk/runtime/usage?granularity=hour&days=90` | 启动时及每 5 分钟 |

- **保留期**按 UTC 时间滚动计算。5 秒出站和连接明细保留 7 天。分钟汇总、小时用量、重启归档及断线记录保留 90 天。每分钟清理过期记录。SQLite 会复用释放的空间。
- **时间范围**采用左闭右开区间。最近 7 天内且跨度不超过 2 小时的查询读取 5 秒明细。其他查询读取分钟汇总。图表按跨度合并数据点，放大到 10 分钟以内可查看 5 秒点。面板显示实际对齐的起止时间。历史区间固定，实时视图每 5 秒刷新。
- **出站**使用累计计数增量。首次读数只建立基线。计数周期改变时保存上一周期的最后读数。实例、规则版本改变后重新建立对应基线。单项计数回退时丢弃该项异常差值并标记不完整。
- **归属**按协议、连接 ID 和开始时间匹配连接。设备优先按 MAC 聚合，缺失时使用来源 IP。目标优先使用域名，缺失时使用目标 IP。短连接可能漏采。截断、缺采、计数异常或采样量超过出站量时，面板保留两边读数并隐藏差额。
- **断线**后继续使用数据库中的基线。跨多个周期的已知增量单列在「用量与归档」，不摊入 5 秒趋势。列表展示最近 500 条。无法观测的时段留空。设备和目标明细从首次采集开始。
- **其他来源**分别统计。规则只覆盖可跟踪的用户态流量。DNS 统计覆盖全局。小时记录按 UTC 起点覆盖写入，按配置时区汇总每日用量。缺失小时留空。面板的 KB、MB、GB 采用 1024 进制。

## 开发与验证

Go 1.26 及以上版本需要启用 CGO，并安装 C 编译器。前端使用 Node.js 24、React 19、TypeScript、Vite 和 Tailwind CSS 4。后端使用 Gin、GORM 和 SQLite。

```sh
make check       # 安装前端依赖、构建、Go 测试、go vet 和 ESLint
make race        # 竞态检测
make build       # 编译嵌入前端的 ./server
make bench       # 测量两档保留期的合成数据占用及查询时间
```

本地开发时，`make dev` 读取 `.env`，默认监听 `127.0.0.1:3070`。可通过 `LISTEN_ADDR` 和 `DB_PATH` 设置本地监听地址与独立数据库路径。另一个终端执行 `make dev-ui` 启动 Vite。面板仅向同源的 `/api/dashboard/` 发送请求。Vite 默认代理到本机 3070 端口。

浏览器测试只连接本机 13070 端口的演示环境。

```sh
make demo
BROWSER_CHANNEL=chrome make e2e
make demo-stop
```

也可在 `dashboard` 下运行 `npx playwright install chromium`，然后在根目录执行 `make e2e`。测试覆盖桌面与手机视口、登录和退出、筛选、各报表、深色模式与自定义时段。

项目不依赖旧脚本、旧数据库或 SSH 隧道。仓库不包含真实凭据。
