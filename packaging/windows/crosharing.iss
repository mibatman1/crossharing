; Inno Setup script for CroSharing Windows installer (v1.0.0)
[Setup]
AppName=CroSharing
AppVersion=1.0.0
DefaultDirName={autopf}\CroSharing
DefaultGroupName=CroSharing
OutputBaseFilename=CroSharing-1.0.0-windows-setup
Compression=lzma2
SolidCompression=yes
ArchitecturesInstallIn64BitMode=x64compatible

[Files]
Source: "..\..\app\build\windows\x64\runner\Release\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{group}\CroSharing"; Filename: "{app}\crosharing.exe"
Name: "{autodesktop}\CroSharing"; Filename: "{app}\crosharing.exe"

[Run]
Filename: "netsh"; Parameters: "advfirewall firewall add rule name=""CroSharing QUIC"" dir=in action=allow protocol=UDP localport=47771 profile=private"; Flags: runhidden
Filename: "netsh"; Parameters: "advfirewall firewall add rule name=""CroSharing WebShare"" dir=in action=allow protocol=TCP localport=47772 profile=private"; Flags: runhidden
Filename: "{app}\crosharing.exe"; Description: "Launch CroSharing"; Flags: nowait postinstall skipifsilent
