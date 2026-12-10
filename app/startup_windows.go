//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func isElevated() bool {
	r, _, _ := shell.NewProc("IsUserAnAdmin").Call()
	return r != 0
}

func hardwareAccessStatus(mode string) string {
	access := "Power Monitor: standard privileges"
	if isElevated() {
		access = "Power Monitor: administrator privileges"
	}
	if mode == "native" {
		return access + " | " + pawnIOStatus()
	}
	if mode == "libre" {
		return access + " | External LibreHardwareMonitor manages its own driver and privileges"
	}
	return access
}

// Use a per-user task, with an interactive logon trigger and Highest run level.
// Registration is deliberately available only after the user starts this app
// elevated and explicitly consents. No stored credentials or UAC bypass.
const elevatedTaskScript = `$ErrorActionPreference='Stop'
$id=[System.Security.Principal.WindowsIdentity]::GetCurrent()
$name='PowerMonitor-Elevated-'+$id.User.Value
$task=Get-ScheduledTask -TaskPath '\' -TaskName $name -ErrorAction SilentlyContinue
switch ($env:PM_STARTUP_ACTION) {
 'query' {
   if ($null -eq $task) { 'absent' }
   elseif ($task.Actions.Count -eq 1 -and $task.Actions[0].Execute -eq $env:PM_STARTUP_EXE -and $task.Actions[0].Arguments -eq '--startup' -and $task.Principal.RunLevel -eq 'Highest' -and $task.State -ne 'Disabled') { 'enabled' }
   else { 'registered' }
 }
 'enable' {
   $action=New-ScheduledTaskAction -Execute $env:PM_STARTUP_EXE -Argument '--startup' -WorkingDirectory (Split-Path -Parent $env:PM_STARTUP_EXE)
   $trigger=New-ScheduledTaskTrigger -AtLogOn -User $id.Name
   $principal=New-ScheduledTaskPrincipal -UserId $id.Name -LogonType Interactive -RunLevel Highest
   $settings=New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -MultipleInstances IgnoreNew
   Register-ScheduledTask -TaskPath '\' -TaskName $name -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
   'enabled'
 }
 'disable' {
   if ($null -ne $task) { Unregister-ScheduledTask -TaskPath '\' -TaskName $name -Confirm:$false }
   'absent'
 }
 default { throw 'Invalid startup action' }
}`

func elevatedStartup(action string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if action != "query" && !isElevated() {
		return "", errors.New("Exit Power Monitor and run it as administrator to change elevated startup.")
	}
	ps := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", elevatedTaskScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = append(os.Environ(), "PM_STARTUP_ACTION="+action, "PM_STARTUP_EXE="+exe)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	status := strings.TrimSpace(string(out))
	if status != "enabled" && status != "registered" && status != "absent" {
		return "", fmt.Errorf("Unexpected Task Scheduler result: %s", status)
	}
	return status, nil
}

func toggleElevatedStartup() {
	if !isElevated() {
		message("Exit Power Monitor, right-click PowerMonitor.exe and select Run as administrator, then use this option again.", 0x40)
		return
	}
	status, err := elevatedStartup("query")
	if err != nil {
		message("Cannot check elevated startup: "+err.Error(), 0x10)
		return
	}
	if status == "enabled" {
		if _, err := elevatedStartup("disable"); err != nil {
			message("Could not disable elevated startup: "+err.Error(), 0x10)
		}
		return
	}
	question := "Start Power Monitor with administrator privileges at every Windows sign-in for hardware access?\n\nOnly enable this for a trusted executable in a protected location. Future Power Monitor updates and its sensor helper will also run elevated. This replaces ordinary startup. You can turn it off from the tray."
	ok, _, _ := u("MessageBoxW").Call(0, ptr(wide(question)), ptr(wide("Power Monitor — elevated startup")), 0x4|0x30|0x100|0x10000)
	if ok != 6 {
		return
	}
	// Disable any existing registry startup only after task registration.
	if _, err := elevatedStartup("enable"); err != nil {
		message("Elevated startup setup failed: "+err.Error(), 0x10)
		return
	}
	if err := setStartup(false); err != nil {
		_, undo := elevatedStartup("disable")
		if undo != nil {
			message("Could not remove ordinary startup or roll back the elevated task. Check both startup options: "+err.Error()+"; "+undo.Error(), 0x10)
			return
		}
		message("Could not remove ordinary startup; elevated startup reverted: "+err.Error(), 0x10)
		return
	}
	message("Elevated startup enabled. Power Monitor will run at your next Windows sign-in.", 0x40)
}

func toggleNormalStartup() {
	if startupEnabled() {
		if err := setStartup(false); err != nil {
			message("Startup setting failed: "+err.Error(), 0x10)
		}
		return
	}
	status, err := elevatedStartup("query")
	if err != nil {
		message("Cannot verify elevated startup state: "+err.Error(), 0x10)
		return
	}
	if status != "absent" {
		message("Turn off the elevated startup option first to avoid launching Power Monitor twice.", 0x40)
		return
	}
	if err := setStartup(true); err != nil {
		message("Startup setting failed: "+err.Error(), 0x10)
	}
}

func openDataFolder(dir string) {
	result, _, _ := shell.NewProc("ShellExecuteW").Call(0, ptr(wide("open")), ptr(wide(dir)), 0, 0, 1)
	if result <= 32 {
		message(fmt.Sprintf("Cannot open data folder: %d", result), 0x10)
	}
}
