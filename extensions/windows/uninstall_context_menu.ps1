$ErrorActionPreference = "SilentlyContinue"

Remove-Item -Path "HKCU:\Software\Classes\*\shell\Zest" -Recurse -Force
Remove-Item -Path "HKCU:\Software\Classes\Directory\Background\shell\Zest" -Recurse -Force
Remove-Item -Path "HKCU:\Software\Zest" -Recurse -Force

Write-Host "已移除 Zest 资源管理器右键菜单。"
