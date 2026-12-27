# v0.10.2734 kurulu, etkilenmiş sunucu: hangi adım geri getiriyor?
$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'
$here=$PSScriptRoot; $root='C:\deney'; $appcmd="$env:windir\System32\inetsrv\appcmd.exe"
New-Item -ItemType Directory -Force $root,"$root\sink","$root\www","$root\data" | Out-Null
Import-Module WebAdministration
curl.exe -fsSL -o "$root\old.exe" https://github.com/cosretr/coremetry/releases/download/v0.10.2734/coremetry-agent.exe
"old $((Get-Item "$root\old.exe").Length) $((Get-FileHash "$root\old.exe").Hash)"
(Get-Content "$here\sink.py") -replace '4318','14319' | Set-Content "$root\sink.py"
Start-Process python -ArgumentList "$root\sink.py","$root\sink" -WindowStyle Hidden
$apps=@( @('komsu','own','OtelVer=1.9.0'), @('secilenown','own','OtelVer=1.9.0'), @('temiz','libs','') )
$port=9000
foreach ($a in $apps) { $n=$a[0]; $dir="$root\www\$n"; $port++; $props=@(); foreach ($p in ($a[2] -split ';')) { if ($p) { $props+="-p:$p" } }
  $o=& dotnet publish "$here\$($a[1])\$($a[1]).csproj" -c Release -o "$dir\bin" @props 2>&1; if ($LASTEXITCODE) { $o | Out-Host; throw "build $n" }
  Remove-Item "$here\$($a[1])\obj","$here\$($a[1])\bin" -Recurse -Force -ErrorAction SilentlyContinue
  $rt=''; $cfg=Get-ChildItem "$dir\bin\*.dll.config" | Select-Object -First 1; if ($cfg) { $x=[xml](Get-Content $cfg.FullName); if ($x.configuration.runtime) { $rt=$x.configuration.runtime.OuterXml }; Remove-Item $cfg.FullName }
  Set-Content "$dir\web.config" "<?xml version=`"1.0`"?><configuration>$rt<system.web><customErrors mode=`"Off`" /><compilation targetFramework=`"4.7.2`" /><httpRuntime targetFramework=`"4.7.2`" /></system.web><system.webServer><handlers><add name=`"h`" path=`"t`" verb=`"*`" type=`"H, $($a[1])`" /></handlers></system.webServer></configuration>"
  New-WebAppPool $n | Out-Null; New-Website -Name $n -Port $port -PhysicalPath $dir -ApplicationPool $n | Out-Null }
function Hit($port) { $code=& curl.exe -s -o "$root\body.txt" -w '%{http_code}' -m 90 "http://localhost:$port/t"; $b=[IO.File]::ReadAllText("$root\body.txt"); if ($code -eq '200') { return $b }; $m=[regex]::Matches($b,'\[(\w+(Exception|Error))[^\]]*\]:?([^\r\n<]{0,160})') | ForEach-Object { $_.Groups[1].Value+$_.Groups[3].Value } | Select-Object -Unique -First 1; "HTTP $code :: $m" }
function All($what) { $port=9000; foreach ($a in $apps) { $port++; $l=''; 1..2 | ForEach-Object { $l=Hit $port }; "RESULT [$what] $($a[0]): $l" } }
function Recycle($n) { & $appcmd recycle apppool $n | Out-Null; Start-Sleep 3 }
function Gac { "RESULT GAC: $((Get-ChildItem "$env:windir\Microsoft.NET\assembly\GAC_MSIL" -Filter 'OpenTelemetry*' | Where-Object { Get-ChildItem $_.FullName -Filter 'v4.0_1.0.0.0__7bd6737fe5b67e3c' }).Name -join ' ')" }
function Spans($n) { Start-Sleep 12; $c=0; Get-ChildItem "$root\sink" -Filter 'v1_traces*' | ForEach-Object { $t=[Text.Encoding]::GetEncoding(28591).GetString([IO.File]::ReadAllBytes($_.FullName)); if ($t -match "(?s)service\.name.{1,8}$n[^0-9a-z]") { $c++ } }; "RESULT spans $n $c"; Get-ChildItem "$root\sink" | Remove-Item -Force }
function Agent { $ErrorActionPreference='Continue'; $o=& $args[0] $args[1..99] 2>&1; "$($args[1..99] -join ' ') => $LASTEXITCODE"; $o | ForEach-Object { "   $_" } }
All 'baslangic'
Set-Content "$root\data\agent.yaml" "gateway:`n  endpoint: http://127.0.0.1:14319`n  protocol: http`n  insecure: true`n  compress: false`nenvironment: deney`nstate_dir: '$root\data\state'`n"
Agent "$root\old.exe" install -config "$root\data\agent.yaml" -dir "$root\app" -log-dir "$root\logs" -iis-pools 'temiz,secilenown'
$exe="$root\app\coremetry-agent.exe"
Agent $exe enable
Start-Sleep 25; Gac; All 'secildi, kimse yeniden baslamadi'
Recycle temiz; Recycle secilenown; Recycle komsu; All 'hepsi yeniden basladi'; Spans temiz
# 1. yalniz disable
Agent $exe disable
Gac; All 'disable'; foreach ($a in $apps) { Recycle $a[0] }; All 'disable + yeniden baslatma'
Agent $exe enable; Start-Sleep 25; foreach ($a in $apps) { Recycle $a[0] }; All 'enable, yeniden secili'
# 2. kendi OpenTelemetry'si olan havuzu secimden cikar, sonra ortak kopyalari kaldir; servis calisiyor
Agent $exe pools select -iis-pools 'temiz'
Start-Sleep 5; All 'secimden cikti'
$sil=@'
Add-Type -AssemblyName System.EnterpriseServices
$p = New-Object System.EnterpriseServices.Internal.Publish
Get-ChildItem 'KLASOR\dotnet\1.21.0\netfx\OpenTelemetry*.dll' | Where-Object { [Reflection.AssemblyName]::GetAssemblyName($_.FullName).FullName -like '*Version=1.0.0.0*7bd6737fe5b67e3c' } | ForEach-Object { $p.GacRemove($_.FullName) }
'@ -replace 'KLASOR',"$root\app"
Set-Content "$root\sil.ps1" $sil; & powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$root\sil.ps1"
Gac; All 'ortak kopyalar silindi, yeniden baslatma yok'
Recycle komsu; Recycle secilenown; All 'silindi + bozuk havuzlar yeniden basladi'
Recycle temiz; All 'silindi + izlenen havuz da yeniden basladi'; Get-ChildItem "$root\sink" | Remove-Item -Force; All 'x'; Spans temiz
# agent geri koyuyor mu? servis yeniden baslayinca ve havuz yeniden secilince
Restart-Service coremetry-agent; Start-Sleep 30; Agent $exe pools select -iis-pools 'temiz'; Gac
# yeniden kurulum (ayni surum)
Agent $exe uninstall; Gac
Agent "$root\old.exe" install -config "$root\data\agent.yaml" -dir "$root\app" -log-dir "$root\logs"; Agent $exe enable; Start-Sleep 30; Gac
foreach ($a in $apps) { Recycle $a[0] }; All 'yeniden kurulum'
# 3. uninstall tek basina
& powershell.exe -NoProfile -Command "Add-Type -AssemblyName System.EnterpriseServices; `$p=New-Object System.EnterpriseServices.Internal.Publish; Get-ChildItem '$root\app\dotnet\1.21.0\netfx\OpenTelemetry*.dll' | %{ `$p.GacInstall(`$_.FullName) }"; Gac
Agent $exe uninstall; Gac; foreach ($a in $apps) { Recycle $a[0] }; All 'yalniz uninstall + yeniden baslatma'
