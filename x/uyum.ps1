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
 @('own13','own','OtelVer=1.3.2','auto'),
 @('own19','own','OtelVer=1.9.0','auto'),
 @('own115','own','OtelVer=1.15.0','auto'),
 @('own121','own','OtelVer=1.21.0','auto'),
 @('plain19','own','OtelVer=1.9.0;DefineConstants=PLAIN','auto'),
 @('libs8','libs','','auto'),
 @('libs8all','libs','','all'),
 @('libs2','libs','DsVer=5.0.1;JsonVer=4.7.2;LogVer=2.1.1;PbVer=3.6.1','auto'),
 @('newer','libs','DsVer=11.0.1;JsonVer=11.0.1;LogVer=11.0.1;PbVer=3.37.1','auto')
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

function Hit($n,$port) { $code=& curl.exe -s -o "$root\body.txt" -w '%{http_code}' -m 90 "http://localhost:$port/t"; $b=''; if (Test-Path "$root\body.txt") { $b=[IO.File]::ReadAllText("$root\body.txt") }; if ($code -eq '200') { return $b }; $m=[regex]::Matches($b,'\[(\w+(Exception|Error)[^\]]*)\]:?([^\r\n<]*)') | ForEach-Object { $_.Groups[1].Value+$_.Groups[3].Value } | Select-Object -Unique; "HTTP $code :: $($m -join ' || ')" }
function Veri($what) { Start-Sleep 25; $files=Get-ChildItem "$root\sink"; foreach ($a in $apps) { $n=$a[0]; $c=@{}; $files | ForEach-Object { $t=[Text.Encoding]::GetEncoding(28591).GetString([IO.File]::ReadAllBytes($_.FullName)); if ($t -match "(?s)service\.name.{1,8}$n[^0-9a-z]") { $k=($_.Name -split '-')[0]; $c[$k]=1+$c[$k]; foreach ($i in 'AspNet','Http') { if ($t.Contains("OpenTelemetry.Instrumentation.$i")) { $c["$k.$i"]=1+$c["$k.$i"] } } } }; "RESULT [$what veri] ${n}: $(($c.GetEnumerator() | Sort-Object Key | ForEach-Object { "$($_.Key)=$($_.Value)" }) -join ' ')" }; "files $($files.Count)"; $files | Remove-Item -Force -ErrorAction SilentlyContinue }
function Phase($what) { "##### $what"; foreach ($a in $apps) { & $appcmd recycle apppool $a[0] | Out-Null }; Start-Sleep 5; $port=9000; foreach ($a in $apps) { $port++; $l=''; 1..4 | ForEach-Object { $l=Hit $a[0] $port }; "RESULT [$what] $($a[0]): $l" } }
function Trace($on) { foreach ($a in $apps) { $n=$a[0]; $v=@{COR_ENABLE_PROFILING='1';COR_PROFILER='{918728DD-259F-4A6A-AC2B-B85E1B658318}';COR_PROFILER_PATH_32="$otel\win-x86\OpenTelemetry.AutoInstrumentation.Native.dll";COR_PROFILER_PATH_64="$otel\win-x64\OpenTelemetry.AutoInstrumentation.Native.dll";OTEL_DOTNET_AUTO_HOME=$otel;OTEL_SERVICE_NAME=$n;OTEL_EXPORTER_OTLP_ENDPOINT='http://127.0.0.1:4318';OTEL_EXPORTER_OTLP_PROTOCOL='http/protobuf';OTEL_LOGS_EXPORTER='none'}
  foreach ($k in $v.Keys) { if ($on) { $x="/+[name='$n'].environmentVariables.[name='$k',value='$($v[$k])']" } else { $x="/-[name='$n'].environmentVariables.[name='$k']" }; & $appcmd set config -section:system.applicationHost/applicationPools $x /commit:apphost | Out-Null } }; Start-Sleep 20 }
Phase 'once'
Trace $true; Phase 'GAC yok, izleniyor'; Veri 'GAC yok, izleniyor'; Trace $false
Add-Type -AssemblyName System.EnterpriseServices
$pub=New-Object System.EnterpriseServices.Internal.Publish
$list=@(Get-ChildItem "$otel\netfx\*.dll")
$frozen=@($list | Where-Object { $_.Name -like 'OpenTelemetry*' -and [Reflection.AssemblyName]::GetAssemblyName($_.FullName).Version.ToString() -eq '1.0.0.0' -and $_.Name -notlike 'OpenTelemetry.AutoInstrumentation*' })
"frozen $($frozen.Name -join ' ')"
$list | Where-Object { $frozen.Name -notcontains $_.Name } | ForEach-Object { $pub.GacInstall($_.FullName) }
Phase 'GAC eksik, izleme yok'
Trace $true; Phase 'GAC eksik, izleniyor'; Veri 'GAC eksik, izleniyor'; Trace $false
$frozen | ForEach-Object { $pub.GacInstall($_.FullName) }
Phase 'GAC tam, izleme yok'
Trace $true; Phase 'GAC tam, izleniyor'; Veri 'GAC tam, izleniyor'; Trace $false
$list | ForEach-Object { $pub.GacRemove($_.FullName) }
"GAC kalan: $((Get-ChildItem "$env:windir\Microsoft.NET\assembly\GAC_MSIL" -Filter 'OpenTelemetry*').Name -join ' ')"
Phase 'GAC silindi, izleme yok'
Get-WinEvent -FilterHashtable @{LogName='System';ProviderName='Microsoft-Windows-WAS'} -MaxEvents 60 -ErrorAction SilentlyContinue | Where-Object { $_.Id -in 5002,5009,5010,5011 } | ForEach-Object { "WAS $($_.Id) $($_.Message -replace '\s+',' ')" }
Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='.NET Runtime'} -MaxEvents 5 -ErrorAction SilentlyContinue | ForEach-Object { "NETRT $($_.Message.Substring(0,[Math]::Min(900,$_.Message.Length)))" }
Get-ChildItem "$env:ProgramData\OpenTelemetry .NET AutoInstrumentation\logs" -Filter '*Native*' -ErrorAction SilentlyContinue | ForEach-Object { Select-String -Path $_.FullName -Pattern '\[error\]|higher version|redirection update' | Select-Object -First 12 | ForEach-Object { "NAT $($_.Line)" } } | Sort-Object -Unique | Select-Object -First 60
