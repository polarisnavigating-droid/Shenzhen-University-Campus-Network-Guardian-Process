# portal

**深圳大学校园网认证命令行工具与守护进程**

跨平台 · 常驻 10 MB · 静默运行 · 开机自启 · 零第三方依赖

```
校园网断了自动重连，不用再手动开浏览器点"连接"。
```

📖 **完整文档在 [`docs/`](docs/README.md)**

---

## 特点

| | |
|---|---|
| **单条命令认证** | 不用切浏览器、不用记 URL |
| **常驻守护** | 网络掉线自动重连，可开机自启 |
| **交互式初始化** | `portal setup` 几步配好，无需手改配置文件 |
| **跨平台** | Windows / Linux |
| **极低占用** | 常驻 10 MB，CPU < 0.1% |
| **完全静默** | 服务模式下不输出任何内容，日志写文件 |
| **单文件分发** | 静态编译，无依赖，拷到哪都能跑 |
| **零第三方依赖** | 只用 Go 标准库，构建不联网 |

---

## 下载

### 方式一：Releases 下载（推荐）

从 [Releases](https://github.com/polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process/releases) 下载对应平台的二进制：

| 平台 | 文件名 |
|---|---|
| Linux x86-64 | `portal-linux-amd64` |
| Linux ARM64 | `portal-linux-arm64` |
| Linux ARM | `portal-linux-arm` |
| Windows x86-64 | `portal-windows-amd64.exe` |
| Windows x86 | `portal-windows-386.exe` |

每个 Release 附带 `SHA256SUMS`，可用于校验完整性：

```bash
sha256sum -c SHA256SUMS
```

### 方式二：一键安装脚本（Linux）

```bash
curl -fsSL https://raw.githubusercontent.com/polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process/main/scripts/install.sh | bash
```

脚本会自动识别架构、下载二进制、校验 SHA256、安装 systemd 用户服务。

### 方式三：包管理器

```bash
# Debian / Ubuntu
sudo apt install ./portal-linux-amd64.deb

# 或直接解压
tar -xzf portal-linux-amd64.tar.gz
```

---

## 编译

需要 Go 1.24 或更高版本。

```bash
git clone https://github.com/polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process.git
cd Shenzhen-University-Campus-Network-Guardian-Process
```

### 构建当前平台

```bash
make build
```

产物在 `build/portal`，静态链接、无外部依赖。

### 交叉编译全部平台

```bash
make cross
```

产出 `build/` 下的 5 个平台二进制 + `SHA256SUMS`：

```
portal-linux-amd64
portal-linux-arm64
portal-linux-arm
portal-windows-amd64.exe
portal-windows-386.exe
```

### 直接用 go

```bash
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o portal .
```

### 常用构建目标

| 命令 | 作用 |
|---|---|
| `make build` | 构建当前平台 |
| `make cross` | 交叉编译全部平台 |
| `make test` | 跑全部测试 |
| `make vet` | 静态检查 |
| `make checksums` | 生成 SHA256 校验文件 |
| `make version` | 打印版本与构建信息 |

---

## 运行

### 初始化

首次使用，交互式完成配置：

```bash
./portal setup
```

向导会依次询问认证服务器地址、学号、密码，保存后立即验证认证是否成功。

> 认证地址从浏览器地址栏复制，需包含 `ac_id` 参数 —— 教学区与宿舍区地址不同。

### 日常使用

```bash
portal login        # 认证一次（已在线则直接显示信息）
portal status       # 查询在线状态
portal logout       # 注销下线
portal daemon       # 常驻保活：掉线自动重连
```

`login` / `status` / `logout` / `run` 都可以省略地址参数 —— 程序会记住上次使用的认证地址。

### 开机自启

```bash
portal install      # 安装并启动自启项
portal uninstall    # 卸载
portal service      # 查看状态
```

### 命令一览

| 命令 | 作用 | 网络 | 账号 |
|---|---|:-:|:-:|
| `setup` | 交互式初始化（首次使用） | ✅ | ✅ |
| `login [URL]` | 认证一次，已在线则直接显示信息 | ✅ | ✅ |
| `status [URL]` | 查询在线状态（在线退出码 0，离线 1） | ✅ | — |
| `logout [URL]` | 注销下线 | ✅ | — |
| `daemon [URL]` | 常驻保活：掉线自动重连 | ✅ | ✅ |
| `check` | 校验账号文件并显示各路径 | ❌ | — |
| `install` / `uninstall` | 安装 / 卸载自启项 | ❌ | — |
| `service` | 查看自启状态 | ❌ | — |
| `version` | 版本与构建信息 | ❌ | — |

全局参数：`--account` `--interval` `--timeout` `--log-rotate` `--log-keep` `--portable` `--verbose` `--multi-nic`

`--multi-nic` 只对 `daemon` 有意义：为**每张网卡的校园网 IP 各守一个会话**。

校园网按 IP 区分会话 —— 同一账号在有线网卡和 WiFi 上各有独立会话，互为备份。
单网卡守护只盯默认路由那一个 IP，另一张网卡掉线时它照样报"在线"，掉线得不到修复。
加上 `--multi-nic` 后，每个地址一条独立守护循环，谁掉线谁自己重连。

---

## 工作原理

深大校园网认证服务器提供网页登录页面（`/srun_portal_pc`）。
本工具直接调用它背后的 HTTP 接口，完成"查询状态 → 认证 → 保持在线"。

```
┌──────────────┐
│  portal   │
└──────┬───────┘
       │  ① GET /srun_portal_pc?ac_id=X&theme=app
       │     ← 拿到认证配置（IP、认证地址、计费参数）
       │
       │  ② GET /cgi-bin/get_challenge
       │     ← 拿到一次性 token
       │
       │  ③ 密码 → HMAC-MD5(token)
       │     用户信息 → 加密 → base64
       │     拼装校验和 SHA1(...)
       │
       │  ④ GET /cgi-bin/srun_portal?action=login
       │     ← 认证成功
       │
       │  ⑤ GET /cgi-bin/rad_user_info
       │     ← 查询在线状态（每 30 秒一次）
       │
       └─  ⑥ 确认掉线 → 回到 ② 重新认证
```

用户信息使用 **XXTEA 变体**加密（token 作密钥），密码用 **HMAC-MD5**，
请求带 **SHA1** 校验和 —— 与认证服务器的实现严格对应。

协议细节见 [docs/protocol.md](docs/protocol.md)。

---

## 可靠性设计

校园网环境千变万化 —— 路由器重启、校园网断网、账号被停机。四个机制扛住：

| 机制 | 作用 |
|---|---|
| **状态机** | 区分"查不到状态"与"确认离线"—— 网络抖动不会踢掉会话 |
| **错误分类** | 欠费、密码错误等永久错误不重试，避免刷屏 |
| **退避 + 抖动** | 指数退避叠加 ±20% 随机抖动，避免校园网恢复时集体重连打爆服务器 |
| **自愈** | 开机网络未就绪能自恢复；换网络/IP 变了能刷新配置；密码改了能重读 |

详见 [docs/architecture.md](docs/architecture.md)。

---

## 资源占用

守护模式实测（Ubuntu 24.04，Go 1.27.4，30 秒轮询，认证后稳态）：

| 指标 | 数值 |
|---|---|
| RSS | 10.1 MB |
| PSS | 5.0 MB |
| USS | 3.3 MB |
| 二进制体积 | 7.1 MB |
| 线程数 | 7 |
| CPU | < 0.1% |

业务堆（存活对象）只占 **0.9 MB** —— 协议实现本身几乎不占内存。

更多见 [docs/operations.md](docs/operations.md)。

---

## 文档

| 文档 | 内容 |
|---|---|
| [docs/architecture.md](docs/architecture.md) | 架构总览：分层结构、各层职责、关键设计决策 |
| [docs/protocol.md](docs/protocol.md) | 协议细节：接口、加密算法、错误码、配置页格式 |
| [docs/deployment.md](docs/deployment.md) | 部署：Linux / Windows、systemd、自启、便携模式 |
| [docs/operations.md](docs/operations.md) | 运维：配置项、日志、资源占用、故障排查 |
| [docs/development.md](docs/development.md) | 开发：代码结构、测试策略、构建发布 |
| [docs/roadmap.md](docs/roadmap.md) | 路线图：当前状态与后续计划 |
| [CHANGELOG.md](CHANGELOG.md) | 变更记录 |

---

## 许可证

MIT
