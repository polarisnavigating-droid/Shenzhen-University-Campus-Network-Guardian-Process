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
| **双区自动切换** | 教学区(SZU_WIFI)与宿舍区(SZU_CTC&CMCC)按 WiFi 自动选协议 |
| **常驻守护** | 网络掉线自动重连，可开机自启 |
| **交互式初始化** | `portal setup` 几步配好，无需手改配置文件 |
| **跨平台** | Windows / Linux |
| **极低占用** | 常驻 10 MB，CPU < 0.1% |
| **完全静默** | 服务模式下不输出任何内容，日志写文件 |
| **单文件分发** | 静态编译，无依赖，拷到哪都能跑 |
| **零第三方依赖** | 只用 Go 标准库，构建不联网 |

### 双区说明

深大两个区域的认证系统不同，portal 按当前 WiFi 名称自动选择：

| WiFi | 区域 | 认证协议 |
|---|---|---|
| `SZU_WIFI` | 教学区 | 深澜(srun)，加密认证 |
| `SZU_CTC&CMCC` | 宿舍区 | Dr.COM(eportal) |
| 其他 / 有线 | — | 先试上次成功的协议，不行两个都试，成功后记住 |

两个区共用同一份账号文件（校园卡号 + 密码）。守护进程在两个区之间移动时
自动切换协议，无需手动干预。

宿舍区还需要一个**认证页地址**（浏览器地址栏里的整条地址，含 `wlanuserip`、
`wlanacip` 等参数 —— Dr.COM 登录必须带它们，缺了服务器返回 503）：

```bash
portal config 'http://172.30.255.42/a79.htm?wlanuserip=172.24.140.83&wlanacname=&wlanacip=172.30.255.41'
```

地址会随 DHCP 变化，IP 变了重新跑一次这条命令即可。

### 装进 PATH

想在任何目录直接敲 `portal`：

```bash
portal config --install-path ~/.local/bin
```

这会把当前二进制复制一份到该目录（`~/.local/bin` 已在多数发行版的 PATH 里）。
重新编译后想用新版，再跑一次这条命令即可。

---

## 下载

### 方式一：Releases 下载（推荐）

从 [Releases](https://github.com/polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process/releases) 下载对应平台的压缩包：

| 平台 | 文件名 |
|---|---|
| Linux x86-64 | `portal-1.1.0-linux-amd64.tar.gz` |
| Linux ARM64 | `portal-1.1.0-linux-arm64.tar.gz` |
| Linux ARM | `portal-1.1.0-linux-arm.tar.gz` |
| Windows x86-64 | `portal-1.1.0-windows-amd64.exe.zip` |
| Windows x86 | `portal-1.1.0-windows-386.exe.zip` |

每个 Release 附带 `SHA256SUMS`，可用于校验完整性：

```bash
sha256sum -c SHA256SUMS
```

解压并使用：

```bash
tar -xzf portal-1.1.0-linux-amd64.tar.gz
mv portal-linux-amd64 portal        # 重命名为 portal,后续命令更短
chmod +x portal
./portal setup                      # 交互式初始化
```

Windows 解压后把 `portal-windows-amd64.exe` 改名为 `portal.exe` 即可。

> 压缩包内含：可执行文件、README、LICENSE、示例账号文件
> `portal-account.txt.example`（复制它并填入真实账号，或直接跑 `portal setup`）。

### 方式二：一键安装脚本（Linux）

```bash
curl -fsSL https://raw.githubusercontent.com/polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process/main/scripts/install.sh | bash
```

脚本会自动识别架构、下载二进制、校验 SHA256、安装 systemd 用户服务。

### 方式三：自行打包

用仓库里的打包脚本产出标准压缩包（不含任何本地配置）：

```bash
make cross
scripts/package.sh          # 产出到 dist/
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

向导会依次询问认证服务器地址（教学区）、宿舍区认证地址（直接回车用默认）、
校园卡号、密码，保存后立即验证认证是否成功。

> 教学区地址从浏览器地址栏复制，需包含 `ac_id` 参数。
> 宿舍区地址是 Dr.COM 门户 base 地址，默认 `http://172.30.255.42:801`。

### 日常使用

```bash
portal login        # 认证一次（已在线则直接显示信息）
portal status       # 查询在线状态
portal logout       # 注销下线
portal daemon       # 常驻保活：掉线自动重连，双区自动切换
```

`login` / `status` / `logout` / `daemon` 都可以省略地址参数 —— 程序会记住上次使用的认证地址，
并按当前 WiFi（SZU_WIFI / SZU_CTC&CMCC）自动选择教学区或宿舍区协议。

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
| `daemon [URL]` | 常驻保活：掉线自动重连，双区自动切换 | ✅ | ✅ |
| `check` | 校验账号文件并显示各路径 | ❌ | — |
| `config [URL]` | 写入宿舍区认证页地址 / 装进 PATH | ❌ | — |
| `install` / `uninstall` | 安装 / 卸载自启项 | ❌ | — |
| `service` | 查看自启状态 | ❌ | — |
| `version` | 版本与构建信息 | ❌ | — |

全局参数：`--account` `--interval` `--timeout` `--log-rotate` `--log-keep` `--portable` `--verbose`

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
