# v0.10.2734 -> yeni ajan, ortak kopyalar kurulu ve komsu bozukken
$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'
$src=Get-Content "$PSScriptRoot\kurtarma.ps1" -Raw
Invoke-Expression ($src.Substring($src.IndexOf('$root='), $src.IndexOf("All 'baslangic'")-$src.IndexOf('$root=')).Insert(0,"`$here='$PSScriptRoot'; "))
$cached="$env:windir\Microsoft.NET\assembly\GAC_MSIL\OpenTelemetry\v4.0_1.0.0.0__7bd6737fe5b67e3c\OpenTelemetry.dll"
function Kopya($w) { "RESULT [$w] ortak kopya: $(Test-Path $cached)" }
Set-Content "$root\data\agent.yaml" "gateway:`n  endpoint: http://127.0.0.1:14319`n  protocol: http`n  insecure: true`n  compress: false`nenvironment: deney`nstate_dir: '$root\data\state'`n"
$new='C:\deney-yeni\coremetry-agent.exe'; $exe="$root\app\coremetry-agent.exe"
# A: yalniz temiz havuz secili
Agent "$root\old.exe" install -config "$root\data\agent.yaml" -dir "$root\app" -log-dir "$root\logs" -iis-pools 'temiz'
Agent $exe enable; Start-Sleep 25; Recycle temiz; Recycle komsu; Kopya 'A eski'; All 'A eski surum'
Agent $exe uninstall
Agent $new install -config "$root\data\agent.yaml" -dir "$root\app" -log-dir "$root\logs"
Agent $exe enable; Start-Sleep 40; Kopya 'A yeni'; All 'A yeni surum, havuzlar yeniden baslamadi'
Recycle komsu; All 'A yeni + bozuk havuz yeniden basladi'
Recycle temiz; Get-ChildItem "$root\sink" | Remove-Item -Force; All 'A yeni + izlenen havuz da'; Spans temiz
Agent $exe pools
Agent $exe uninstall
# B: eski ajan kendi OpenTelemetry'si olan havuzu da izliyor
Agent "$root\old.exe" install -config "$root\data\agent.yaml" -dir "$root\app" -log-dir "$root\logs"
# eski ajan yalniz isaret yoksa kaydeder: isareti sil
Get-ChildItem "$root\app\dotnet\1.21.0" -Force -Filter '.coremetry-gac-*' | Remove-Item -Force
Agent $exe enable; Agent $exe pools select -iis-pools 'temiz,secilenown'; Start-Sleep 20
if (-not (Test-Path $cached)) { & powershell.exe -NoProfile -Command "Add-Type -AssemblyName System.EnterpriseServices; `$p=New-Object System.EnterpriseServices.Internal.Publish; Get-ChildItem '$root\app\dotnet\1.21.0\netfx\OpenTelemetry*.dll' | %{ `$p.GacInstall(`$_.FullName) }" }
Recycle temiz; Recycle secilenown; Kopya 'B eski'; All 'B eski surum'
Agent $exe uninstall
Agent $new install -config "$root\data\agent.yaml" -dir "$root\app" -log-dir "$root\logs"
Agent $exe enable; Start-Sleep 40; Kopya 'B yeni'; All 'B yeni surum'
Agent $exe pools
Get-Content "$root\logs\agent.log" | Select-String 'iis-tracing' | Select-Object -Last 25 | ForEach-Object { "LOG $($_.Line)" }
