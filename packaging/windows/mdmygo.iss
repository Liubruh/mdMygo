; mdMygo Windows User Installer (Inno Setup 6)
; Default installs to %LocalAppData%\Programs\mdMygo (no admin required, compatible with built-in auto-updater).

#ifndef AppVersion
  #define AppVersion "1.0.0"
#endif
#ifndef AppNumericVersion
  #define AppNumericVersion "1.0.0.0"
#endif
#ifndef SourceExe
  #define SourceExe "..\..\mdmygo.exe"
#endif
#ifndef OutputBaseFilename
  #define OutputBaseFilename "mdmygo-windows-amd64-setup"
#endif
#ifndef ArchMode
  #define ArchMode "x64compatible"
#endif

[Setup]
AppId={{7E8E2A5C-4D9B-4C7A-9F21-8B6D3C1E5A42}
AppName=mdMygo
AppVersion={#AppVersion}
AppVerName=mdMygo {#AppVersion}
AppPublisher=Liubruh
AppPublisherURL=https://github.com/Liubruh/mdMygo
AppSupportURL=https://github.com/Liubruh/mdMygo/issues
AppUpdatesURL=https://github.com/Liubruh/mdMygo/releases
VersionInfoVersion={#AppNumericVersion}
DefaultDirName={localappdata}\Programs\mdMygo
DefaultGroupName=mdMygo
AllowNoIcons=yes
PrivilegesRequired=lowest
ArchitecturesAllowed={#ArchMode}
ArchitecturesInstallIn64BitMode={#ArchMode}
SetupIconFile=..\..\internal\assets\sprout_icon.ico
UninstallDisplayIcon={app}\mdmygo.exe
UninstallDisplayName=mdMygo
LicenseFile=..\..\LICENSE
OutputDir=..\..\dist
OutputBaseFilename={#OutputBaseFilename}
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
RestartApplications=no
ChangesAssociations=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "Create a &desktop shortcut"; GroupDescription: "Additional shortcuts:"
Name: "contextmenu"; Description: "Add 'Open with mdMygo' to Explorer context menu & register .md / .pdf file associations"; GroupDescription: "Windows Explorer integration:"

[Files]
Source: "{#SourceExe}"; DestDir: "{app}"; DestName: "mdmygo.exe"; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\mdMygo"; Filename: "{app}\mdmygo.exe"
Name: "{autodesktop}\mdMygo"; Filename: "{app}\mdmygo.exe"; Tasks: desktopicon

[Registry]
; Mirrors internal/integration/integration_windows.go (HKCU only, no admin needed, cleanly removable on uninstall)
Root: HKCU; Subkey: "Software\Classes\*\shell\MdMygoOpen"; ValueType: string; ValueName: ""; ValueData: "用 mdMygo 打开"; Flags: uninsdeletekey; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\*\shell\MdMygoOpen"; ValueType: string; ValueName: "Icon"; ValueData: """{app}\mdmygo.exe"",0"; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\*\shell\MdMygoOpen\command"; ValueType: string; ValueName: ""; ValueData: """{app}\mdmygo.exe"" ""%1"""; Tasks: contextmenu

Root: HKCU; Subkey: "Software\Classes\Directory\shell\MdMygoOpen"; ValueType: string; ValueName: ""; ValueData: "用 mdMygo 打开文件夹"; Flags: uninsdeletekey; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Directory\shell\MdMygoOpen"; ValueType: string; ValueName: "Icon"; ValueData: """{app}\mdmygo.exe"",0"; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Directory\shell\MdMygoOpen\command"; ValueType: string; ValueName: ""; ValueData: """{app}\mdmygo.exe"" ""%V"""; Tasks: contextmenu

Root: HKCU; Subkey: "Software\Classes\Directory\Background\shell\MdMygoOpen"; ValueType: string; ValueName: ""; ValueData: "用 mdMygo 打开此文件夹"; Flags: uninsdeletekey; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Directory\Background\shell\MdMygoOpen"; ValueType: string; ValueName: "Icon"; ValueData: """{app}\mdmygo.exe"",0"; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Directory\Background\shell\MdMygoOpen\command"; ValueType: string; ValueName: ""; ValueData: """{app}\mdmygo.exe"" ""%V"""; Tasks: contextmenu

Root: HKCU; Subkey: "Software\Classes\Applications\mdmygo.exe"; ValueType: string; ValueName: "FriendlyAppName"; ValueData: "mdMygo Markdown & PDF 编辑器"; Flags: uninsdeletekey; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Applications\mdmygo.exe\DefaultIcon"; ValueType: string; ValueName: ""; ValueData: """{app}\mdmygo.exe"",0"; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Applications\mdmygo.exe\shell\open\command"; ValueType: string; ValueName: ""; ValueData: """{app}\mdmygo.exe"" ""%1"""; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Applications\mdmygo.exe\SupportedTypes"; ValueType: string; ValueName: ".md"; ValueData: ""; Flags: uninsdeletevalue; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Applications\mdmygo.exe\SupportedTypes"; ValueType: string; ValueName: ".markdown"; ValueData: ""; Flags: uninsdeletevalue; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Applications\mdmygo.exe\SupportedTypes"; ValueType: string; ValueName: ".mdown"; ValueData: ""; Flags: uninsdeletevalue; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Applications\mdmygo.exe\SupportedTypes"; ValueType: string; ValueName: ".txt"; ValueData: ""; Flags: uninsdeletevalue; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Applications\mdmygo.exe\SupportedTypes"; ValueType: string; ValueName: ".pdf"; ValueData: ""; Flags: uninsdeletevalue; Tasks: contextmenu

Root: HKCU; Subkey: "Software\Classes\mdMygo.Markdown"; ValueType: string; ValueName: ""; ValueData: "Markdown Document (mdMygo)"; Flags: uninsdeletekey; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\mdMygo.Markdown\DefaultIcon"; ValueType: string; ValueName: ""; ValueData: """{app}\mdmygo.exe"",0"; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\mdMygo.Markdown\shell\open\command"; ValueType: string; ValueName: ""; ValueData: """{app}\mdmygo.exe"" ""%1"""; Tasks: contextmenu

Root: HKCU; Subkey: "Software\Classes\mdMygo.PDF"; ValueType: string; ValueName: ""; ValueData: "PDF Document (mdMygo)"; Flags: uninsdeletekey; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\mdMygo.PDF\DefaultIcon"; ValueType: string; ValueName: ""; ValueData: """{app}\mdmygo.exe"",0"; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\mdMygo.PDF\shell\open\command"; ValueType: string; ValueName: ""; ValueData: """{app}\mdmygo.exe"" ""%1"""; Tasks: contextmenu

Root: HKCU; Subkey: "Software\Classes\.md\OpenWithProgids"; ValueType: string; ValueName: "mdMygo.Markdown"; ValueData: ""; Flags: uninsdeletevalue; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\.markdown\OpenWithProgids"; ValueType: string; ValueName: "mdMygo.Markdown"; ValueData: ""; Flags: uninsdeletevalue; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\.mdown\OpenWithProgids"; ValueType: string; ValueName: "mdMygo.Markdown"; ValueData: ""; Flags: uninsdeletevalue; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\.pdf\OpenWithProgids"; ValueType: string; ValueName: "mdMygo.PDF"; ValueData: ""; Flags: uninsdeletevalue; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\.pdf\OpenWithList\mdmygo.exe"; ValueType: string; ValueName: ""; ValueData: ""; Flags: uninsdeletekey; Tasks: contextmenu

; Unconditional uninstall cleanup for keys registered inside app Settings even if installer task was unchecked
Root: HKCU; Subkey: "Software\Classes\*\shell\MdMygoOpen"; ValueType: none; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\Classes\SystemFileAssociations\.pdf\shell\MdMygoOpen"; ValueType: none; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\Classes\Directory\shell\MdMygoOpen"; ValueType: none; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\Classes\Directory\Background\shell\MdMygoOpen"; ValueType: none; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\Classes\Applications\mdmygo.exe"; ValueType: none; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\Classes\mdMygo.Markdown"; ValueType: none; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\Classes\mdMygo.PDF"; ValueType: none; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\Classes\.md\OpenWithProgids"; ValueType: none; ValueName: "mdMygo.Markdown"; Flags: uninsdeletevalue dontcreatekey
Root: HKCU; Subkey: "Software\Classes\.markdown\OpenWithProgids"; ValueType: none; ValueName: "mdMygo.Markdown"; Flags: uninsdeletevalue dontcreatekey
Root: HKCU; Subkey: "Software\Classes\.mdown\OpenWithProgids"; ValueType: none; ValueName: "mdMygo.Markdown"; Flags: uninsdeletevalue dontcreatekey
Root: HKCU; Subkey: "Software\Classes\.pdf\OpenWithProgids"; ValueType: none; ValueName: "mdMygo.PDF"; Flags: uninsdeletevalue dontcreatekey
Root: HKCU; Subkey: "Software\Classes\.pdf\OpenWithList\mdmygo.exe"; ValueType: none; Flags: uninsdeletekey dontcreatekey

[Run]
Filename: "{app}\mdmygo.exe"; Description: "{cm:LaunchProgram,mdMygo}"; Flags: nowait postinstall skipifsilent
