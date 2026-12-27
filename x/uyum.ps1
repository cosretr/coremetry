$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'
$here=$PSScriptRoot; $root='C:\deney'; $appcmd="$env:windir\System32\inetsrv\appcmd.exe"
New-Item -ItemType Directory -Force $root,"$root\sink","$root\www" | Out-Null
Import-Module WebAdministration
$zip="$root\otel.zip"
curl.exe -fsSL -o $zip https://github.com/open-telemetry/opentelemetry-dotnet-instrumentation/releases/download/v1.21.0/opentelemetry-dotnet-instrumentation-windows.zip
if ((Get-FileHash $zip -Algorithm SHA256).Hash -ne 'BA158D746E5144C9BF9B25BA1127750DFF5B007990AD66AAC741850AF7E8A901') { throw 'sha256' }
$otel="$root\otel"; Expand-Archive $zip $otel
Start-Process python -ArgumentList "$here\sink.py","$root\sink" -WindowStyle Hidden

# name, project, msbuild properties, redirect mode
$apps=@(
 @('own19','own','OtelVer=1.9.0','auto'),
 @('own122','own','OtelVer=1.22.0','auto'),
 @('libs8','libs','','auto'),
 @('libs8all','libs','','all'),
 @('libs6','libs','DsVer=6.0.1;JsonVer=6.0.10;LogVer=6.0.0;PbVer=3.21.12','auto'),
 @('libs2','libs','DsVer=4.7.1;JsonVer=4.7.2;LogVer=2.1.1;PbVer=3.6.1','auto'),
 @('newer','libs','DsVer=11.0.1;JsonVer=11.0.1;LogVer=11.0.1;PbVer=3.37.1','auto'),
 @('newerbare','libs','DsVer=11.0.1;JsonVer=11.0.1;LogVer=11.0.1;PbVer=3.37.1','none')
)
$port=9000
foreach ($a in $apps) {
  $n=$a[0]; $dir="$root\www\$n"; $port++
  $props=@(); foreach ($p in ($a[2] -split ';')) { if ($p) { $props+="-p:$p" } }
  $o=& dotnet publish "$here\$($a[1])\$($a[1]).csproj" -c Release -o "$dir\bin" @props 2>&1
  if ($LASTEXITCODE) { $o | Out-Host; throw "build $n" }
  Remove-Item "$here\$($a[1])\obj","$here\$($a[1])\bin" -Recurse -Force -ErrorAction SilentlyContinue
  $rt=''
  $cfg=Get-ChildItem "$dir\bin\*.dll.config" | Select-Object -First 1
  if ($cfg) { $x=[xml](Get-Content $cfg.FullName); if ($x.configuration.runtime) { $rt=$x.configuration.runtime.OuterXml }; Remove-Item $cfg.FullName }
  if ($a[3] -eq 'none') { $rt='' }
  if ($a[3] -eq 'all') { $rt=$rt -replace 'oldVersion="0\.0\.0\.0-[0-9.]+"','oldVersion="0.0.0.0-65535.65535.65535.65535"' }
  Set-Content "$dir\web.config" "<?xml version=`"1.0`"?><configuration>$rt<system.web><customErrors mode=`"Off`" /><compilation targetFramework=`"4.7.2`" /><httpRuntime targetFramework=`"4.7.2`" /></system.web><system.webServer><handlers><add name=`"h`" path=`"t`" verb=`"*`" type=`"H, $($a[1])`" /></handlers><httpErrors errorMode=`"Detailed`" /></system.webServer></configuration>"
  "=== $n"; ($rt -replace '><',">`n<") -split "`n" | Select-String 'assemblyIdentity|bindingRedirect' | ForEach-Object { $_.Line }
  New-WebAppPool $n | Out-Null; New-Website -Name $n -Port $port -PhysicalPath $dir -ApplicationPool $n | Out-Null
}
Get-ChildItem "$otel\netfx\*.dll" | ForEach-Object { $a=[Reflection.AssemblyName]::GetAssemblyName($_.FullName); "PKG $($a.Name) $($a.Version) $((Get-Item $_.FullName).VersionInfo.FileVersion)" }

function Hit($n,$port) { try { (Invoke-WebRequest "http://localhost:$port/t" -UseBasicParsing -TimeoutSec 90).Content } catch { $r=$_.Exception.Response; if ($r) { $b=(New-Object IO.StreamReader($r.GetResponseStream())).ReadToEnd(); $m=[regex]::Match($b,'<title>(.*?)</title>','Singleline').Groups[1].Value; $m2=[regex]::Matches($b,'(\[[A-Za-z]+Exception[^\]]*\].*?)<','Singleline') | Select-Object -Last 1; "HTTP $([int]$r.StatusCode) $m $m2" } else { "FAIL $($_.Exception.Message)" } } }
function Phase($what) { "##### $what"; $port=9000; foreach ($a in $apps) { $port++; & $appcmd recycle apppool $a[0] | Out-Null }; Start-Sleep 5; $port=9000; foreach ($a in $apps) { $port++; $l=''; 1..4 | ForEach-Object { $l=Hit $a[0] $port }; "RESULT [$what] $($a[0]): $l" } }
Phase 'once'
# GAC, as the upstream module does
Add-Type -AssemblyName System.EnterpriseServices
$pub=New-Object System.EnterpriseServices.Internal.Publish
$rel=(Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\NET Framework Setup\NDP\v4\Full').Release; "Release $rel"
$list=@(Get-ChildItem "$otel\netfx\*.dll")+@(Get-ChildItem "$otel\netfx\net472\*.dll" -ErrorAction SilentlyContinue)
Get-ChildItem "$otel\netfx\net472\*.link" -ErrorAction SilentlyContinue | ForEach-Object { $list+=Get-Item "$otel\netfx\$((Get-Content $_.FullName).Trim())\$($_.BaseName)" }
$list | ForEach-Object { $pub.GacInstall($_.FullName) }; "GAC $($list.Count)"
Phase 'GAC var, izleme yok'
foreach ($a in $apps) { $n=$a[0]; $v=@{COR_ENABLE_PROFILING='1';COR_PROFILER='{918728DD-259F-4A6A-AC2B-B85E1B658318}';COR_PROFILER_PATH_32="$otel\win-x86\OpenTelemetry.AutoInstrumentation.Native.dll";COR_PROFILER_PATH_64="$otel\win-x64\OpenTelemetry.AutoInstrumentation.Native.dll";OTEL_DOTNET_AUTO_HOME=$otel;OTEL_SERVICE_NAME=$n;OTEL_EXPORTER_OTLP_ENDPOINT='http://127.0.0.1:4318';OTEL_EXPORTER_OTLP_PROTOCOL='http/protobuf';OTEL_LOGS_EXPORTER='none'}
  foreach ($k in $v.Keys) { & $appcmd set config -section:system.applicationHost/applicationPools "/+[name='$n'].environmentVariables.[name='$k',value='$($v[$k])']" /commit:apphost | Out-Null } }
Start-Sleep 20
Phase 'izleniyor'
Start-Sleep 20
Phase 'izleniyor 2'
Start-Sleep 20
foreach ($a in $apps) { $n=$a[0]; $c=@{}; Get-ChildItem "$root\sink" | ForEach-Object { $t=[Text.Encoding]::ASCII.GetString([IO.File]::ReadAllBytes($_.FullName)); if ($t -match "service\.name.{1,8}$([regex]::Escape($n))\W") { $k=($_.Name -split '-')[0]; $c[$k]=1+$c[$k]; if ($t.Contains('Instrumentation.AspNet')) { $c["$k.aspnet"]=1+$c["$k.aspnet"] } } }; "RESULT [veri] ${n}: $(($c.GetEnumerator() | ForEach-Object { "$($_.Key)=$($_.Value)" }) -join ' ')" }
Get-WinEvent -FilterHashtable @{LogName='System';ProviderName='Microsoft-Windows-WAS'} -MaxEvents 60 -ErrorAction SilentlyContinue | Where-Object { $_.Id -in 5002,5009,5010,5011 } | ForEach-Object { "WAS $($_.Id) $($_.Message -replace '\s+',' ')" }
Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='.NET Runtime'} -MaxEvents 5 -ErrorAction SilentlyContinue | ForEach-Object { "NETRT $($_.Message.Substring(0,[Math]::Min(900,$_.Message.Length)))" }
Get-ChildItem "$env:ProgramData\OpenTelemetry .NET AutoInstrumentation\logs" -Filter '*Native*' -ErrorAction SilentlyContinue | ForEach-Object { Select-String -Path $_.FullName -Pattern '\[error\]|higher version|redirection update' | Select-Object -First 12 | ForEach-Object { "NAT $($_.Line)" } } | Sort-Object -Unique | Select-Object -First 60
