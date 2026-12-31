package dotnetauto

import (
	"encoding/base64"
	"errors"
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

// namesVar holds the assemblies refsScript asks about: "|" between them, ";"
// between the ways to write one.
const namesVar = "COREMETRY_GAC_NAMES"

// refsScript asks the cache who keeps an assembly there. System.EnterpriseServices
// has no call for that, so it goes to the interface of the cache itself
// (IInstallReferenceEnum of fusion.h). One line per assembly, the text in
// Base64: names of products come in any language. ~ stands for a double quote.
const refsScript = `$ErrorActionPreference = 'Stop'
$code = '
using System;
using System.Runtime.InteropServices;
[ComImport, Guid(~582dac66-e678-449f-aba6-6faaec8a9394~), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
public interface ICoremetryRef { [PreserveSig] int Get(out IntPtr data, uint flags, IntPtr reserved); }
[ComImport, Guid(~56b1a988-7c0c-4aa2-8639-c3eb5a90226f~), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
public interface ICoremetryRefs { [PreserveSig] int Next(out ICoremetryRef item, uint flags, IntPtr reserved); }
[StructLayout(LayoutKind.Sequential)]
public struct CoremetryRef {
  public uint Size; public uint Flags; public Guid Scheme;
  [MarshalAs(UnmanagedType.LPWStr)] public string Id;
  [MarshalAs(UnmanagedType.LPWStr)] public string Text;
}
public static class CoremetryGac {
  [DllImport(~fusion.dll~)] static extern int CreateAssemblyNameObject(out IntPtr name, [MarshalAs(UnmanagedType.LPWStr)] string text, uint flags, IntPtr reserved);
  [DllImport(~fusion.dll~)] static extern int CreateInstallReferenceEnum(out ICoremetryRefs refs, IntPtr name, uint flags, IntPtr reserved);
  public static string List(string text) {
    IntPtr name;
    int hr = CreateAssemblyNameObject(out name, text, 1, IntPtr.Zero);
    if (hr != 0) return ~!~ + hr.ToString(~x8~);
    try {
      string all = ~~;
      ICoremetryRefs refs;
      hr = CreateInstallReferenceEnum(out refs, name, 0, IntPtr.Zero);
      while (hr == 0 && refs != null) {
        ICoremetryRef item; IntPtr data;
        hr = refs.Next(out item, 0, IntPtr.Zero);
        if (hr != 0 || item == null) break;
        hr = item.Get(out data, 0, IntPtr.Zero);
        if (hr != 0) break;
        CoremetryRef r = (CoremetryRef)Marshal.PtrToStructure(data, typeof(CoremetryRef));
        all += r.Scheme.ToString() + (char)9 + r.Id + (char)9 + r.Text + (char)10;
      }
      if (hr != 0 && hr != 1 && hr != unchecked((int)0x80070103)) return ~!~ + hr.ToString(~x8~);
      return all;
    } finally { Marshal.Release(name); }
  }
}'
Add-Type -IgnoreWarnings -TypeDefinition $code.Replace('~', [string][char]34)
foreach ($ways in $env:COREMETRY_GAC_NAMES.Split('|')) {
  $said = ''
  foreach ($name in $ways.Split(';')) {
    $said = [CoremetryGac]::List($name)
    if (-not $said.StartsWith('!')) { break }
  }
  [Console]::Out.WriteLine('=' + [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($said)))
}
exit 0
`

// refNames is the value of namesVar.
func refNames(of []Place) string {
	var all []string
	for _, a := range of {
		s := a.identity()
		if cpu := kinds[a.Kind]; cpu != "" {
			s = s + ", processorArchitecture=" + cpu + ";" + s
		}
		all = append(all, s)
	}
	return strings.Join(all, "|")
}

// installer — the scheme of references that Windows Installer keeps. They do
// not name the product.
const installer = "25df0fc1-7f97-4070-add7-4b13bbfd7cb8"

// parseRefs reads what refsScript prints about n assemblies.
func parseRefs(out string, n int) ([][]string, error) {
	var all [][]string
	for line := range strings.Lines(out) {
		b64, ok := strings.CutPrefix(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, err
		}
		if code, bad := strings.CutPrefix(string(b), "!"); bad {
			return nil, errors.New("fusion 0x" + code)
		}
		var refs []string
		for ref := range strings.Lines(string(b)) {
			f := strings.Split(strings.TrimRight(ref, "\n"), "\t")
			switch {
			case strings.EqualFold(f[0], installer):
				refs = append(refs, "Windows Installer ile kurulmuş bir ürün")
			case len(f) == 3 && f[2] != "" && f[2] != f[1]:
				refs = append(refs, f[2]+" ("+f[1]+")")
			case len(f) >= 2 && f[1] != "":
				refs = append(refs, f[1])
			default:
				refs = append(refs, "adı yazmayan bir ürün")
			}
		}
		slices.Sort(refs)
		all = append(all, slices.Compact(refs))
	}
	if len(all) != n {
		return nil, errors.New("unexpected answer")
	}
	return all, nil
}
