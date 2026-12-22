; The installer for a Windows PC: per user, so it needs no administrator, and
; the agent can update itself. Build it with
;   iscc /DVersion=1.2.0 argus-agent.iss
; with argus-agent-tray-windows-amd64.exe in the same folder.
#ifndef Version
  #define Version "0.0.0"
#endif
#define Program "Argus Agent.exe"

[Setup]
AppId={{6C0B6F0E-6E0B-4C5B-9C3B-3D0B3E5B7A11}
AppName=Argus Agent
AppVersion={#Version}
VersionInfoVersion={#Version}
AppPublisher=Argus
AppPublisherURL=https://github.com/lostb053/Argus100
DefaultDirName={localappdata}\Programs\Argus Agent
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
DisableProgramGroupPage=yes
DisableDirPage=yes
WizardStyle=modern
SetupIconFile=..\cmd\argus-agent\argus-agent.ico
UninstallDisplayIcon={app}\{#Program}
OutputDir=.
OutputBaseFilename=argus-agent-setup
Compression=lzma2
SolidCompression=yes
CloseApplications=no

[Tasks]
Name: autostart; Description: "Start when I sign in to Windows"

[Files]
Source: "argus-agent-tray-windows-amd64.exe"; DestDir: "{app}"; DestName: "{#Program}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\Argus Agent"; Filename: "{app}\{#Program}"; WorkingDir: "{app}"

[Registry]
; The same value as the switch in the app's settings (internal/autostart).
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "Argus Agent"; \
  ValueData: """{app}\{#Program}"" -tray -background -config ""{app}\config.yaml"""; Tasks: autostart
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: none; ValueName: "Argus Agent"; Flags: uninsdeletevalue dontcreatekey

[Run]
Filename: "{app}\{#Program}"; WorkingDir: "{app}"; Description: "Open Argus Agent"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
; The config, the database and its backups stay.
Type: filesandordirs; Name: "{app}\window"

[Code]
// Stops the agent and its window, but none that runs from another folder.
procedure StopAgent;
var
  Code: Integer;
begin
  Exec('powershell.exe', '-NoProfile -ExecutionPolicy Bypass -Command "Get-Process ''Argus Agent'', ''ArgusAgent'' -ErrorAction SilentlyContinue | ' +
    'Where-Object { $_.Path -like ''' + ExpandConstant('{app}') + '\*'' } | Stop-Process -Force -PassThru | Wait-Process -Timeout 10"',
    '', SW_HIDE, ewWaitUntilTerminated, Code);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  StopAgent;
  Result := '';
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
begin
  if Step = usUninstall then StopAgent;
end;
