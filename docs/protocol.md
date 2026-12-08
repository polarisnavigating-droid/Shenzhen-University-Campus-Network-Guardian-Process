# 协议与运行时

> 协议细节、测试策略与资源模型。架构总览看 [architecture.md](architecture.md)。

## 协议细节

### 端点

| 路径 | 方法 | 用途 |
|---|---|---|
| `/srun_portal_pc?ac_id=X&theme=app` | GET | 配置页(HTML,含各配置块) |
| `/cgi-bin/get_challenge` | GET | 获取挑战 token |
| `/cgi-bin/rad_user_info` | GET | 查询在线状态与账户信息 |
| `/cgi-bin/srun_portal?action=login` | GET | 登录 / 注销 |
| `/cgi-bin/rad_user_dm` | GET | DM 注销 |

全部是 GET + `callback=jsonp`,响应形如 `jsonp({...})`。

### 登录流程

```
0. GET /srun_portal_pc?ac_id=&theme=app     ← 建立门户会话(取 cookie)
   然后所有后续请求带上 Cookie / Referer / User-Agent

1. GET /cgi-bin/get_challenge?username=&ip=
   → token

2. hmacPassword = HMAC-MD5(password, token)

3. info = "{SRBX1}" + base64_srun(XXTEA_srun(JSON({
       username, password, ip, acid, enc_ver:"srun_bx1"
   }), token))

4. chksum = SHA1(
       (token+username)(token+hmacPassword)(token+acid)
       (token+ip)(token+200)(token+0)(token+info)
   )

5. GET /cgi-bin/srun_portal?action=login
     &username=...&password={MD5}<hmacPassword>
     &info=...&chksum=...&ac_id=&ip=&n=200&type=0&double_stack=
   → {error:"ok"}

6. 轮询 /cgi-bin/rad_user_info 确认在线(最多 3 次,间隔 1s)
```

### 会话与超时

| 现象 | 原因 |
|---|---|
| 登录请求一直不返回,直到客户端超时 | 缺门户会话(cookie):登录前必须先访问门户页 |
| 拿到 challenge 但登录报 `sign_error` | 请求缺 `Referer` / `User-Agent`,门户不认 |
| 登录耗时 25~60 秒 | 服务端就是这么慢,**不要**沿用原版 JS 的 3 秒上限 |
| 会话约 30 秒后被回收 | 服务端按"最近一次查询"判断活跃;查询间隔太长就被当成闲置 |

第 4 行的 3 秒上限来自原版 JS 的 `promiseAny([...], 3000)` —— 那是浏览器里的
假设,对深大服务器不成立,会让守护进程永远重连不上。本实现放宽到 90 秒。

第 5 行的 30 秒回收窗口意味着**轮询间隔必须显著小于它**;`rad_user_info`
查询本身就是保活动作(服务端把查询时间当作最近活跃时间)。

### 多网卡

校园网按 IP 区分会话:同一账号在有线网卡与 WiFi 上各有独立会话。
服务端只认**请求的源 IP**,所以给某张网卡认证时:

- 请求的源 IP 必须是那张网卡的地址
- 请求还必须从那张网卡出去 —— 绑定源 IP 不够,默认路由可能把包送到另一张网卡
  (Linux 用 `SO_BINDTODEVICE` 指定出口网卡)

### 特殊分支

`error=="ok" && suc_msg=="ip_already_online_error"` → 本机 IP 已被其他账号占用:
先 DM 注销,再完整重登一次(最多一次,防死循环)。

### 双栈

`double_stack` 参数:未开启双栈恒为 `0`;开启时向当前页面 IP 认证传 `1`,
向另一栈认证传 `0`。

### 注销签名

```
sign = SHA1(time + username + ip + unbind + time)
```

注意 `time` 出现**两次** —— 这是服务器侧的协议约定,不要"修正"。

### 配置页解析

配置页是 HTML,数据放在 `<script id="xxx">` 里(内容为原始 JSON,无 HTML 实体转义):

```html
<script id="acid">"2"</script>
<script id="ip">"172.28.145.79"</script>
<script id="portal">{"AuthIP":"",...,"TrafficCarry":1000,...}</script>
<div id="cliVersion">3.0.0</div>
```

用正则提取(而非 HTML 解析器)—— 零依赖,且只取需要的 5 个块。

`cliVersion` 缺失 → 报"版本过低或服务端不支持 CLI"。

`TrafficCarry` 决定流量进位基数(1000 或 1024),必须透传到展示层 ——
写死 1024 会让流量显示偏小 7%。

---

## 测试策略

| 层次 | 手段 | 覆盖 |
|---|---|---|
| 加密 | 黄金向量逐字节断言 | XXTEA、base64、HMAC、SHA1、chksum |
| 协议 | `httptest` 假服务端 | 登录、错误翻译、ip_already 分支、注销 |
| 解析 | 表驱动单测 | 配置页、JSONP、ac_id、宽容类型 |
| 守护 | 可注入的客户端替身 | 状态转换、退避、抖动、去重、刷新、凭据重载 |
| 平台 | 路径/锁/轮转/原子写入单测 | 跨平台逻辑不依赖真实 OS |
| 并发 | `go test -race` | 并发写日志、状态变量 |
| 异常输入 | `go test -fuzz` | 配置页、JSONP、ac_id、宽容类型 |
| 端到端 | 真实服务器 | 登录、状态、注销、守护 |

**假服务端的设计原则:裁判不用被测代码。**
假服务端用黄金向量独立重算 `info`/`chksum`/`sign` 并断言客户端发来的值,
而不是调用生产代码的加密函数 —— 否则就是自己验自己。

### 模糊测试

```bash
go test -fuzz=FuzzParseConfigPage -fuzztime 30s
```

目标:配置页解析、JSONP 剥壳、`ac_id` 解析、宽容数值类型。
要求:不 panic、不死循环、不无界分配。

---

## 资源模型

### 内存构成(实测,认证后稳态)

| 部分 | 大小 | 性质 |
|---|---|---|
| 二进制代码页 | 6.8 MB | 内核可回收;多实例时在页面缓存里共享 |
| Go GC 系统 | 2.7 MB | 运行时固定开销,实测不可压 |
| 业务堆(存活对象) | 0.9 MB | 含 TLS/HTTP 缓冲,已接近最小 |
| Go immortal metadata | 1.3 MB | 运行时元数据,不回收 |
| **RSS** | **10.2 MB** | |
| **PSS** | **5.6 MB** | 系统总量核算口径 |
| **USS** | **4.2 MB** | 进程独占开销 |

**业务堆只占 0.9 MB** —— 协议实现本身几乎不占内存。

### 三种内存口径的区别

| 口径 | 含义 | 何时用 |
|---|---|---|
| RSS | 驻留物理内存,含共享页 | 观察进程本身 |
| PSS | 共享页按使用者分摊 | **系统总量核算** |
| USS | 独占物理内存 | 进程真实开销 |

代码页在系统页面缓存里,**多个实例共享同一份物理页**。
所以单看 RSS 会把共享页全算进来(10.2 MB),
而 PSS 只有 5.6 MB —— 后者才是"这个程序占了系统多少内存"的答案。

### 优化记录

| 优化 | 效果 |
|---|---|
| `GOMAXPROCS=1`(守护模式) | 线程 19 → 6,匿名内存 4.63 → 3.35 MB |
| HTTP 连接池收紧 | `MaxIdleConns` 4→2、`MaxIdleConnsPerHost` 2→1 |
| `GOMEMLIMIT=6MiB` + `GOGC=50` | 堆 6.3 → 4.0 MB |

**实测无收益、因而未采用的方案:**

| 尝试 | 结果 |
|---|---|
| 启动后 `debug.FreeOSMemory()` | `Sys` 完全不降 —— 页标记为可归还,但内核不立即回收 |
| `GOMEMLIMIT` 调小(3/2 MiB) | **反而升高** —— GC 更激进 → Go 创建更多 M 线程补偿,线程栈开销抵消堆节省 |
| `GOGC` 调高/关闭 | GC 元数据不变(2.67-2.87 MB) |
| 错误码表改生成式 switch | 347 条 ≈ 16 KB,占匿名内存 0.5% |
| 去掉 `regexp` 依赖 | 2 个正则 ≈ 9 KB |
| 业务层临时分配优化 | 业务堆总共才 0.9 MB,收益上限极小 |

这些"看起来该优化"的点,实测收益都在噪声内 —— **没有收益的改动不做**。

### 内存观测

```bash
PORTAL_METRICS=60 portal daemon
```

默认关闭。开启后周期性记录堆/GC 指标到日志:

```
内存指标  堆存活=0.90MB 堆已用=1.59MB 堆空闲=6.03MB 已归还OS=5.96MB
         栈=0.38MB GC系统=2.66MB 总Sys=13.09MB GC次数=281 协程=5 GOMAXPROCS=1
```

不引入常驻 HTTP 调试端点 —— 那是给库用的,这里只需要写日志。

### 为什么刚启动时更小

刚启动时约 7.6MB —— 很多代码页还没被 touch(Linux 按需分页)。
跑满一轮认证/查询循环后全部驻留,才是稳态值。

**测量必须以认证完成后的数据为准。**

### CPU 与网络

30 秒轮询下 CPU < 0.1%,每轮 1 次 HTTP 请求。
HTTP 连接池开启 keep-alive,长期轮询不会产生大量 TIME_WAIT。

### 磁盘

| 项 | 大小 |
|---|---|
| 二进制 | 7.1 MB |
| 日志 + 锁 | < 200 KB(轮转上限约 20 MB) |
| 账号 + 记忆文件 | < 200 B |

---

