; Installer Windows (Inno Setup 6). Costruzione: iscc /DVersione=2.0.0 installer\telecomando.iss
#ifndef Versione
  #define Versione "0.0.0"
#endif

[Setup]
AppId={{6B1B0E0E-3C8B-4B0B-9C2E-7A3F5E0F2D41}
AppName=PC Remote Control
AppVersion={#Versione}
AppPublisher=PC Remote Control
DefaultDirName={autopf}\TelecomandoPC
DisableDirPage=yes
DisableProgramGroupPage=yes
DisableReadyPage=yes
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
OutputDir=..\dist
OutputBaseFilename=PC-Remote-Control-Installer
UninstallDisplayName=PC Remote Control
UninstallDisplayIcon={app}\TelecomandoPC.exe
WizardStyle=modern
Compression=lzma2
SolidCompression=yes
UsePreviousTasks=no

[Languages]
Name: "it"; MessagesFile: "compiler:Languages\Italian.isl"

[Tasks]
Name: "avviorapido"; Description: "Rendi affidabile l'accensione a distanza (disattiva «Avvio rapido» di Windows)"
Name: "vecchia"; Description: "Rimuovi la vecchia versione (solo dopo aver provato la nuova)"; Flags: unchecked; Check: VecchiaPresente

[Files]
Source: "..\dist\TelecomandoPC.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\PC Remote Control"; Filename: "{app}\TelecomandoPC.exe"

[Run]
Filename: "{app}\TelecomandoPC.exe"; Parameters: "pannello"; Description: "Collega questo PC alla centralina"; Flags: postinstall nowait

[UninstallRun]
Filename: "{app}\TelecomandoPC.exe"; Parameters: "rimuovi"; Flags: runhidden waituntilterminated; RunOnceId: "rimuovi"

[Code]
function VecchiaPresente: Boolean;
begin
  Result := DirExists(ExpandConstant('{commonappdata}\PCRemoteControl'));
end;

function Lancia(Cosa: String): Boolean;
var
  Codice: Integer;
begin
  Result := Exec(ExpandConstant('{app}\TelecomandoPC.exe'), Cosa, '', SW_HIDE, ewWaitUntilTerminated, Codice) and (Codice = 0);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  if FileExists(ExpandConstant('{app}\TelecomandoPC.exe')) and not Lancia('ferma') then
    Result := 'Non riesco a fermare la versione già installata. Riavvia il PC e riprova.';
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep <> ssPostInstall then
    Exit;
  if not Lancia('installa') then
    MsgBox('Il programma è stato copiato ma non si è avviato. Riavvia il PC ed esegui di nuovo questo installer.', mbError, MB_OK);
  if WizardIsTaskSelected('avviorapido') then
    Lancia('avvio-rapido-no');
  if WizardIsTaskSelected('vecchia') and not Lancia('rimuovi-vecchia') then
    MsgBox('La vecchia versione non è stata rimossa del tutto. Riavvia il PC ed esegui di nuovo questo installer.', mbError, MB_OK);
end;
