# 部署指南

> 安装、配置与开机自启。命令速查看 [../README.md](../README.md)。

## 安装与编译

下载、编译的完整步骤见 [../README.md](../README.md#下载) 与
[../README.md](../README.md#编译)。本节只讲部署相关的差异。

构建产物:

```bash
make build     # build/portal        当前平台
make cross     # build/ 下 5 个平台 + SHA256SUMS
```


## 配置

配置文件位置、便携模式、GC 参数等见 [operations.md](operations.md#配置)。

部署相关的两点:

- **账号文件放哪** —— 用户级服务用 `~/.config/srun/portal-account.txt`;
  系统级服务建议放 `/etc/srun/portal-account.txt`(权限 600)并在 unit 里用
  `--account` 指定
- **认证地址** —— `portal setup` 会记录地址到 `.srun_portal.json`,
  之后 `login` / `run` 可省略 URL 参数


## 部署

### Linux

**用户级服务**(不需要 sudo,登录后自启):

```bash
portal install
systemctl --user status portal
```

**系统级服务**(开机即跑,不依赖登录):

```bash
sudo cp build/portal /usr/local/bin/
sudo mkdir -p /etc/srun
sudo cp portal-account.txt /etc/srun/
sudo chmod 600 /etc/srun/portal-account.txt

sudo cp systemd/portal.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now portal
journalctl -u portal -f
```

> 两套 unit 的区别:`portal install` 生成的是**用户级**
> (`~/.config/systemd/user/`,`WantedBy=default.target`,随用户登录启动);
> `systemd/portal.service` 是**系统级**模板
> (`/etc/systemd/system/`,`WantedBy=multi-user.target`,开机即跑)。
> 系统级服务需要在 unit 里加上账号文件路径:
>
> ```ini
> Environment="PORTAL_URL=https://net.szu.edu.cn/srun_portal_pc?ac_id=2"
> ExecStart=/usr/local/bin/portal daemon --account /etc/srun/portal-account.txt
> ```

**一键安装脚本**(Linux 用户级):

```bash
curl -fsSL https://raw.githubusercontent.com/polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process/main/scripts/install.sh | bash
```

脚本会下载对应架构的二进制、校验 SHA256、安装 systemd 用户服务,
并提示你配置账号文件。

**单文件分发**:

```bash
mkdir -p ~/srun && cp build/portal ~/srun/
cp portal-account.txt ~/srun/
~/srun/portal daemon --portable
```

### Windows

```cmd
mkdir C:\Tools\srun
copy build\portal.exe C:\Tools\srun\
copy portal-account.txt C:\Tools\srun\
copy .srun_portal.json C:\Tools\srun\

C:\Tools\srun\portal.exe install
```

卸载:

```cmd
C:\Tools\srun\portal.exe uninstall
```

> Windows 上采用**登录自启**(注册表 Run 键),免管理员权限。
> 也可用 `.\windows\install-service.ps1` 手动注册。

---

---

## 开机自启

### 自愈能力

| 场景 | 行为 |
|---|---|
| **开机时网络未就绪** | 初始化失败会退避重试,网络恢复后自动开始工作 |
| **网络切换 / IP 变了** | 认证连续失败 3 次后自动刷新配置(重拉配置页 + 网卡地址校正) |
| **用户改了密码** | 认证失败时按需重读账号文件 |
| **手动 login/logout 与守护冲突** | 认证锁串行化,不会产生重复会话 |
