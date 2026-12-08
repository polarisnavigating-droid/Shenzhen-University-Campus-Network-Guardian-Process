# portal 文档索引

深圳大学校园网认证守护进程的项目文档。

| 文档 | 内容 |
|---|---|
| [../README.md](../README.md) | 项目介绍、快速上手、命令速查 |
| [architecture.md](architecture.md) | 架构总览：分层结构、各层职责、关键设计决策 |
| [protocol.md](protocol.md) | 协议细节：接口、加密算法、错误码、配置页格式、测试策略 |
| [deployment.md](deployment.md) | 部署：Linux / Windows、systemd、自启、便携模式 |
| [operations.md](operations.md) | 运维：初始化向导、配置项、日志、资源占用、故障排查 |
| [development.md](development.md) | 开发：代码结构、测试策略、构建发布、设计取舍 |
| [roadmap.md](roadmap.md) | 路线图：当前状态与后续计划 |

## 阅读路径

**第一次用** → [../README.md](../README.md) 的「快速上手」

**想部署** → [deployment.md](deployment.md)

**出了故障** → [operations.md](operations.md) 的「故障排查」

**想改代码** → [architecture.md](architecture.md) → [development.md](development.md)

**想理解协议** → [protocol.md](protocol.md)

**想参与开发** → [roadmap.md](roadmap.md) 看看待办

## 项目定位

深大校园网（Srun 认证协议）的命令行客户端与守护进程。

协议层针对的是 Srun 认证协议本身，因此代码里的 `srun` 包是**协议名**而非产品名；
项目面向的是深大校园网的具体部署（如 `net.szu.edu.cn`，`TrafficCarry=1000` 进位）。
