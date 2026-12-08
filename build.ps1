$ErrorActionPreference = "Stop"
go mod tidy
go build -trimpath -ldflags="-H windowsgui -s -w" -o DiscordPhoenixInstaller.exe .
$sizeMB = [math]::Round((Get-Item "DiscordPhoenixInstaller.exe").Length / 1MB, 2)
Write-Host "Built DiscordPhoenixInstaller.exe ($sizeMB MB)" -ForegroundColor Green
