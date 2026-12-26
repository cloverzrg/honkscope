# HonkScope 开发约定

使用简体中文。修改前先检查本地 Git 状态，保留已有改动。

## 代码目录

- `cmd/server` 负责配置、HTTP 服务和进程退出。`cmd/mockhonk` 仅用于本地测试。
- `internal/honk` 负责上游认证、响应校验和连接身份。`internal/collector` 负责独立定时任务。
- `internal/store` 管理 SQLite 建表、原子记账、查询和清理。`internal/handler` 负责面板会话和 API。
- `dashboard/src` 是 React 源码。`internal/dashboard/static/dist` 由 Vite 生成，Go 在构建时嵌入。

## 统计约束

- 5 秒明细保留 7 天。分钟汇总和全局历史保留 90 天。单次查询只读一档。
- 基线、增量和采样覆盖信息一起提交。分别处理连接实例、规则版本和出站计数周期。
- 不把全局用量、出站计数、规则计数和连接采样相加。断线增量单列，缺采与零流量分开。
- 采集凭据只供后端使用。所有监控 API 都要校验面板会话。不要提交凭据、数据卷、构建产物或实际网络记录。

## 验证

Go 修改运行 `gofmt`、`make test` 和 `make vet`。采集和存储改动补充边界测试，并运行 `make race`。前端修改运行 `make check`。涉及交互时用 `make demo` 和 `make e2e` 检查桌面与手机视口。
