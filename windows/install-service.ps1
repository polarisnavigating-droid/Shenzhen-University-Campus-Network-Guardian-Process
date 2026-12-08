# portal Windows 登录自启安装脚本
#
# 只实现「登录自启」(注册表 Run 键),不实现原生 Windows 服务。
# 原因:原生服务需要实现 SCM 生命周期接口,否则服务管理器无法正常停止进程。
#
# 用法:
#   .\install-service.ps1 -ExePath "C:\Tools\portal.exe" -Url "https://net.szu.edu.cn/srun_portal_pc?ac_id=1"
# 卸载:
#   .\install-service.ps1 -Uninstall

param(
    [string]$ExePath = "",
    [string]$Url = "",
    [switch]$Uninstall
)

$ErrorActionPreference = "Stop"
$ServiceName = "portal"
$RunKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"

function Remove-RunKey {
    if (Test-Path $RunKey) {
        $existing = Get-ItemProperty -Path $RunKey -Name $ServiceName -ErrorAction SilentlyContinue
        if ($existing) {
            Remove-ItemProperty -Path $RunKey -Name $ServiceName -ErrorAction SilentlyContinue
            Write-Host "已删除登录自启注册项。"
        } else {
            Write-Host "未找到登录自启注册项(本来就没装)。"
        }
    }
}

if ($Uninstall) {
    Remove-RunKey
    exit 0
}

if (-not $ExePath) {
    Write-Error "必须指定 -ExePath"
    exit 1
}
if (-not (Test-Path $ExePath)) {
    Write-Error "找不到可执行文件: $ExePath"
    exit 1
}
$ExePath = (Resolve-Path $ExePath).Path

# 路径含空格时必须加引号,否则命令行解析会把它拆开
$cmd = "`"$ExePath`" run"
if ($Url) {
    $cmd += " `"$Url`""
}

Write-Host "注册登录自启..."
New-ItemProperty -Path $RunKey -Name $ServiceName -Value $cmd -PropertyType String -Force | Out-Null
Write-Host "已写入: $RunKey\$ServiceName"
Write-Host "值: $cmd"
Write-Host ""
Write-Host "用户下次登录后自动启动。立即启动请手动运行上面的命令。"
