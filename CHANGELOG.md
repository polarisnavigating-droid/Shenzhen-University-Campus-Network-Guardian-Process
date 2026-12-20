# Changelog

本文件记录 portal 的重要变更。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [未发布]

### 新增
- **双区支持:宿舍区 Dr.COM 认证自动切换**
  - 按 WiFi 名称自动选择协议:`SZU_WIFI` → 教学区(srun),`SZU_CTC&CMCC` → 宿舍区(Dr.COM eportal)
  - 未知网络(有线/陌生 WiFi):先试上次成功的协议,失败则两个都试,成功后记住(`lastProto` 记忆文件字段)
  - 守护进程跨区移动时自动换协议,状态机/退避/错误分类语义不变
  - 新增 `internal/drcom` 协议适配(无加密、JSONP、按来源 IP 会话)与 `internal/router` 路由层
  - `platform.WiFiSSID()` SSID 探测(Linux nmcli/iwgetid,Windows netsh),探测失败归入"未知"而非误判
  - setup 向导新增"宿舍区认证地址/认证页地址"步骤
  - 记忆文件新增 `drcomURL`/`drcomPageURL`/`lastProto` 字段,旧配置文件完全兼容
  - 新增 `portal config` 子命令:写入宿舍区认证页地址、`--install-path` 把程序装进 PATH
- **修复**
  - Dr.COM 登录请求必须带 `wlan_user_ip`/`wlan_ac_ip` 等网络参数,缺失时服务器返回 503
    (本机 IP 从网卡探测,AC IP 从认证页 URL 解析)
  - 记忆文件整文件覆写会抹掉另一区配置 —— 改为读-改-写
  - 认证错误分类只认英文 `password`,Dr.COM 的中文"密码错误"被误判为可重试
- **`portal setup` 交互式初始化向导**
  - 依次询问认证地址 / 校园卡号 / 密码,保存后立即验证认证
  - 认证地址格式校验(协议、路径、ac_id 参数)与就地重试
  - 认证失败按错误类别给出排查方向(凭据问题 / 网络问题)
  - 已有配置时提供"重新配置 / 只重新认证 / 取消"选择
  - 密码输入不回显(Unix termios / Windows 控制台模式,均无第三方依赖)
  - 无 TTY 环境直接报错退出,不阻塞脚本与 CI
- 内存观测开关 `PORTAL_METRICS=<秒>`,周期性记录堆/GC 指标到日志

### 修复
- **登录必然失败:补齐门户会话与超时**
  - 登录前先访问门户页建立会话(cookie),此前缺失时服务器会挂起登录请求不响应
  - 登录请求带浏览器请求头(Referer / User-Agent),此前缺失时门户拿不到 challenge
  - 登录整体时限由 3 秒放宽到 90 秒:深大服务器实测要 25~60 秒才回应,
    沿用原版 JS 的 `promiseAny 3000` 会导致守护进程永远重连不上
  - HTTP 客户端启用 cookie jar

### 变更
- 交叉编译目标移除 macOS,仅保留 Windows 与 Linux
- 文档结构重构:README 聚焦下载/编译/运行,细节下沉到 `docs/`

## [1.1.0] - 2026-12-05

### 新增
- **守护生命周期自愈**
  - 启动时网络未就绪自动退避重试,不再直接退出(开机自启场景关键)
  - 认证连续失败 3 次后自动刷新配置(应对网络切换导致 IP 变更)
  - 认证失败时按需重读账号文件(应对用户中途改密码)
- **认证操作协调**
  - 跨进程认证锁,手动 `login`/`logout` 与守护自动认证互斥
  - 双栈并发认证时取消落败方,避免重复会话
- **配置读写一致性**
  - 记忆文件的读与写共用同一套路径规则,消除"写了读不到"
- **动态日志轮转**
  - 写入时检查文件大小,异常风暴也撑不满磁盘
  - 重复错误 5 分钟窗口内只记一次,窗口结束输出累计次数
- **内存优化**
  - 守护模式 `GOMAXPROCS=1`:OS 线程 19 → 6,匿名内存降 29%
  - HTTP 连接池收紧,减少常驻连接
- **可观测性**
  - `PORTAL_METRICS` 内存指标记录
  - `scripts/measure_mem.sh` 采样 RSS/PSS/USS/堆
- **版本信息**
  - 构建时注入 version / commit / build time / Go 版本
- **发布工程**
  - GitHub Actions:测试 → 交叉编译 → 自动创建 Release
  - `SHA256SUMS` 校验和生成

### 修复
- 服务端在错误响应中返回数字型 `ecode` 时解析崩溃
- 状态查询失败被误判为掉线,导致网络抖动踢掉会话
- 退避上限实际为配置值的 1.2 倍(抖动在截断之后计算)

## [1.0.0] - 2026-12-03

首个可用版本。

### 新增
- 深大校园网(Srun 认证协议)的认证、查询、注销
- 常驻守护:保活 + 掉线自动重连 + 指数退避 + 随机抖动
- 守护状态机:区分"查不到状态"与"确认离线"
- 错误分类:临时 / 永久 / 未知,23 个永久错误码人工归类
- 跨平台单实例锁(Linux flock / Windows LockFileEx)
- Linux systemd 用户服务、Windows 登录自启安装
- 便携模式:配置与日志同目录
- 结构化 JSON 日志
- 黄金向量验证(加密逐字节比对 + 独立假服务端复核)
- Race 检测与模糊测试

[未发布]: https://github.com/polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process/compare/v1.1.0...HEAD
[1.1.0]: https://github.com/polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process/releases/tag/v1.1.0
[1.0.0]: https://github.com/polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process/releases/tag/v1.0.0
