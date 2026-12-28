package dotnetauto

import (
	"slices"
	"strings"
)

// childEnv is the environment of Windows PowerShell: ours without
// PSModulePath. An agent started from PowerShell 7 has the module folders of
// that version in it, and 5.1 would take its cmdlets from there, which it
// cannot load. Without the variable it finds its own.
func childEnv(environ []string, more ...string) []string {
	return append(slices.DeleteFunc(slices.Clone(environ), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return strings.EqualFold(name, "PSModulePath")
	}), more...)
}

// listVar names the file with one assembly path per line.
const listVar = "COREMETRY_GAC_LIST"

// registerScript does what Register-AssembliesInGAC of the upstream module
// does. unregisterScript takes assemblies out. Publish reports no failure, so
// each assembly is looked up afterwards: the file, because its folder stays
// for a while when a process has it loaded. No double quotes: they travel on a
// command line.
const (
	registerScript   = scriptHead + "$publish.GacInstall($dll)" + scriptLook + "if (-not $found) { $bad += $name.Name }" + scriptTail
	unregisterScript = scriptHead + "$publish.GacRemove($dll)" + scriptLook + "if ($found) { $bad += $name.Name }" + scriptTail
)

const scriptHead = `$ErrorActionPreference = 'Stop'
[void][System.Reflection.Assembly]::Load('System.EnterpriseServices, Version=4.0.0.0, Culture=neutral, PublicKeyToken=b03f5f7f11d50a3a')
$publish = New-Object System.EnterpriseServices.Internal.Publish
$cache = [System.IO.Path]::Combine($env:windir, 'Microsoft.NET\assembly')
$bad = @()
foreach ($dll in [System.IO.File]::ReadAllLines($env:COREMETRY_GAC_LIST)) {
  `
const scriptLook = `
  $name = [System.Reflection.AssemblyName]::GetAssemblyName($dll)
  $token = $name.GetPublicKeyToken()
  if (-not $token) { continue }
  $token = -join ($token | ForEach-Object { $_.ToString('x2') })
  $folder = 'v4.0_{0}_{1}_{2}' -f $name.Version, $name.CultureInfo.Name, $token
  $found = $false
  foreach ($kind in 'GAC_MSIL', 'GAC_64', 'GAC_32') {
    if (Test-Path -LiteralPath ([System.IO.Path]::Combine($cache, $kind, $name.Name, $folder) + '\' + $name.Name + '.dll')) { $found = $true }
  }
  `
const scriptTail = `
}
if ($bad.Count -gt 0) { Write-Output ('failed for: ' + ($bad -join ', ')); exit 3 }
exit 0
`
