package upgrade

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

// A separate system process holds neither the running executable nor its YARA DLL.
// Pass paths as data, never as PowerShell source.
const replaceScript = `
$ErrorActionPreference = 'Stop'
$stage = $env:UPGRADE_STAGE
$targets = [ordered]@{
 'SKILL.md' = $env:UPGRADE_SKILL
 'yara_x_capi.dll' = $env:UPGRADE_DLL
 'program' = $env:UPGRADE_EXE
}
$done = [Collections.Stack]::new()
try {
 Wait-Process -Id $env:UPGRADE_PID -ErrorAction SilentlyContinue
 $path = [IO.Path]::Combine([IO.Path]::GetDirectoryName($env:UPGRADE_EXE), '.upgrade.lock')
 $lock = [IO.File]::Open($path, 'OpenOrCreate', 'ReadWrite', 'None')
 foreach ($name in $targets.Keys) {
  $target = $targets[$name]
  if (!$target) { continue }
  $source = [IO.Path]::Combine($stage, $name)
  if ([IO.File]::Exists($target)) {
   if ([IO.File]::GetAttributes($target) -band [IO.FileAttributes]::ReparsePoint) {
    throw 'Unsafe upgrade target'
   }
   [IO.File]::Replace($source, $target, "$source.old")
  } else {
   [IO.File]::Move($source, $target)
  }
  $done.Push($name)
 }
} catch {
 [Console]::Error.WriteLine($_.Exception.Message)
 $failed = $true
 if ($source -and [IO.File]::Exists("$source.old")) { $done.Push($name) }
 while ($done.Count) {
  $name = $done.Pop()
  $old = [IO.Path]::Combine($stage, "$name.old")
  try {
   if (![IO.File]::Exists($old)) {
    [IO.File]::Delete($targets[$name])
   } elseif ([IO.File]::Exists($targets[$name])) {
    [IO.File]::Replace($old, $targets[$name], "$old.failed")
   } else {
    [IO.File]::Move($old, $targets[$name])
   }
  } catch {
   [Console]::Error.WriteLine($_.Exception.Message)
   $keep = $true
  }
 }
} finally {
 if ($lock) { $lock.Dispose() }
}
if (!$keep) { [IO.Directory]::Delete($stage, $true) }
if ($failed) { exit 1 }
`

func replaceFiles(stage, exe, skill string) (bool, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return false, err
	}
	dll := ""
	if _, err = os.Stat(filepath.Join(stage, dllName)); err == nil {
		dll = filepath.Join(filepath.Dir(exe), dllName)
	} else if !os.IsNotExist(err) {
		return false, err
	}
	shell := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	// #nosec G204 -- System directory and a constant command.
	cmd := exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command", replaceScript)
	cmd.Env = append(os.Environ(), "UPGRADE_STAGE="+stage, "UPGRADE_EXE="+exe,
		"UPGRADE_SKILL="+skill, "UPGRADE_DLL="+dll, "UPGRADE_PID="+strconv.Itoa(os.Getpid()))
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return false, err
	}
	return true, cmd.Process.Release()
}
