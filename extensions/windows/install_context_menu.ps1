param(
    [Parameter(Mandatory=$true)]
    [string]$ZestExePath
)

$ErrorActionPreference = "Stop"
$exe = (Resolve-Path $ZestExePath).Path

$fileRoot = "HKCU:\Software\Classes\*\shell\Zest"
$bgRoot   = "HKCU:\Software\Classes\Directory\Background\shell\Zest"

New-Item -Path $fileRoot -Force | Out-Null
New-ItemProperty -Path $fileRoot -Name "MUIVerb" -Value "Zest 工具" -PropertyType String -Force | Out-Null
New-ItemProperty -Path $fileRoot -Name "ExtendedSubCommandsKey" -Value "Software\Zest\FileContext" -PropertyType String -Force | Out-Null

$fileCmds = @(
    @{ Key = "01_pin";   Label = "使用 Zest 贴图";      Args = '--rc-action vision-pin "%1"' },
    @{ Key = "02_hash";  Label = "计算文件校验和";      Args = '--rc-action hash "%1"' },
    @{ Key = "03_shred"; Label = "使用 Zest 彻底删除";  Args = '--rc-action shred "%1"' }
)
foreach ($item in $fileCmds) {
    $sub = "HKCU:\Software\Zest\FileContext\shell\$($item.Key)"
    New-Item -Path "$sub\command" -Force | Out-Null
    New-ItemProperty -Path $sub -Name "MUIVerb" -Value $item.Label -PropertyType String -Force | Out-Null
    Set-Item -Path "$sub\command" -Value "`"$exe`" $($item.Args)"
}

New-Item -Path $bgRoot -Force | Out-Null
New-ItemProperty -Path $bgRoot -Name "MUIVerb" -Value "Zest 新建文件" -PropertyType String -Force | Out-Null
New-ItemProperty -Path $bgRoot -Name "ExtendedSubCommandsKey" -Value "Software\Zest\BgContext" -PropertyType String -Force | Out-Null

$bgCmds = @(
    @{ Key = "01_go";  Label = "新建 Go 源码 (.go)";   Args = '--rc-action new-file --dir "%V" --ext .go' },
    @{ Key = "02_md";  Label = "新建 Markdown (.md)";  Args = '--rc-action new-file --dir "%V" --ext .md' },
    @{ Key = "03_txt"; Label = "新建纯文本 (.txt)";    Args = '--rc-action new-file --dir "%V" --ext .txt' }
)
foreach ($item in $bgCmds) {
    $sub = "HKCU:\Software\Zest\BgContext\shell\$($item.Key)"
    New-Item -Path "$sub\command" -Force | Out-Null
    New-ItemProperty -Path $sub -Name "MUIVerb" -Value $item.Label -PropertyType String -Force | Out-Null
    Set-Item -Path "$sub\command" -Value "`"$exe`" $($item.Args)"
}

Write-Host "已为当前用户安装 Zest 资源管理器右键菜单。"
