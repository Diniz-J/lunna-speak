; Instalador do lunna-speak (Inno Setup 6).
;
; Decisoes registradas em docs/RELEASE.md:
;   * instalacao POR USUARIO (PrivilegesRequired=lowest): nao pede UAC, e o
;     app nao precisa de privilegio para funcionar. Reduz atrito e evita que o
;     usuario rode o app elevado sem motivo.
;   * NAO embarca modelo: o app baixa no primeiro uso e confere o SHA-256.
;   * ArchitecturesAllowed=x64compatible: o whisper-server distribuido e x64.
;
; Uso: ISCC.exe /DMyAppVersion=1.2.3 installer\inno\lunna-speak.iss

#define MyAppName "lunna-speak"
#define MyAppPublisher "Rodrigo Diniz"
#define MyAppURL "https://github.com/Diniz-J/lunna-speak"
#define MyAppExeName "lunna-speak.exe"
#ifndef MyAppVersion
  #define MyAppVersion "0.0.0"
#endif

[Setup]
AppId={{B7F3A1D2-5C4E-4A6B-9E8D-0F1A2B3C4D5E}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
AppPublisherURL={#MyAppURL}
AppSupportURL={#MyAppURL}/issues
; O mutex que o app segura enquanto roda (ADR-017). Com ele, instalar por cima
; ou desinstalar pede para fechar o app antes, em vez de falhar no arquivo em
; uso. O nome sem prefixo vale para a sessao, o mesmo que `Local\`.
AppMutex={#MyAppName}
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\..\dist\installer
OutputBaseFilename=lunna-speak-{#MyAppVersion}-setup
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
; Sem assinatura de codigo, o SmartScreen avisa na primeira execucao.
; docs/RELEASE.md explica o plano (reputacao + instrucao no README + hash
; publicado na release). NAO ha truque que remova o aviso sem certificado.
LicenseFile=..\..\LICENSE
; O icone do PROPRIO instalador. Sem esta linha ele sai com o icone padrao do
; Inno Setup -- um .exe estranho pedindo para instalar algo, que e exatamente
; a primeira impressao que nao se quer sem assinatura de codigo (R-04).
; O arquivo e gerado da marca do app por scripts\make-icon.mjs (ADR-015).
SetupIconFile=..\..\assets\windows\lunna-speak.ico
; O icone da entrada em "Aplicativos e Recursos" vem do executavel, que agora
; tem recurso de icone proprio.
UninstallDisplayIcon={app}\{#MyAppExeName}

[Languages]
Name: "brazilianportuguese"; MessagesFile: "compiler:Languages\BrazilianPortuguese.isl"

[Tasks]
Name: "startupicon"; Description: "Iniciar o {#MyAppName} com o Windows"; GroupDescription: "Opcoes:"; Flags: unchecked
Name: "desktopicon"; Description: "Criar atalho na area de trabalho"; GroupDescription: "Opcoes:"; Flags: unchecked

[Files]
Source: "..\..\dist\lunna-speak.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\dist\lunnactl.exe";    DestDir: "{app}"; Flags: ignoreversion
; Motor: variante CPU, baixada por scripts\fetch-whisper-server.ps1 antes do
; empacotamento. As variantes de GPU sao baixadas pelo app, sob demanda.
Source: "..\..\engine\*";             DestDir: "{app}\engine"; Flags: ignoreversion recursesubdirs createallsubdirs skipifsourcedoesntexist
Source: "..\..\README.md";            DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\LICENSE";              DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon
Name: "{userstartup}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: startupicon

[Run]
Filename: "{app}\{#MyAppExeName}"; Description: "Abrir o {#MyAppName}"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
; Log e cache saem; a CONFIGURACAO, o HISTORICO e os MODELOS ficam, porque
; desinstalar nao e o mesmo que querer perder o dicionario de termos e 1,5 GB
; de modelo. O README documenta como apagar tudo manualmente.
Type: filesandordirs; Name: "{localappdata}\lunna-speak\logs"

[Code]
// WebView2 e requisito do Wails. Em Windows 11 e na maioria dos Windows 10
// atualizados ele ja vem instalado; checar e avisar e melhor que falhar na
// primeira abertura com uma janela branca.
function IsWebView2Installed(): Boolean;
var
  v: String;
begin
  Result :=
    RegQueryStringValue(HKLM, 'SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', v) or
    RegQueryStringValue(HKCU, 'SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', v);
end;

// O whisper-server depende do runtime do Visual C++, que o instalador nao leva.
// Sem ele a janela abre, mas o motor nao sobe.
function IsVCRuntimeInstalled(): Boolean;
begin
  Result :=
    FileExists(ExpandConstant('{sys}\vcruntime140.dll')) and
    FileExists(ExpandConstant('{sys}\vcruntime140_1.dll')) and
    FileExists(ExpandConstant('{sys}\msvcp140.dll')) and
    FileExists(ExpandConstant('{sys}\vcomp140.dll'));
end;

function InitializeSetup(): Boolean;
begin
  Result := True;
  // So avisa: a instalacao segue, e o runtime pode ser instalado depois.
  if not IsVCRuntimeInstalled() then
    SuppressibleMsgBox('O "Microsoft Visual C++ Redistributable" (x64) nao foi encontrado. ' +
      'Sem ele o lunna-speak abre, mas nao transcreve.' + #13#10#13#10 +
      'Baixe em https://aka.ms/vs/17/release/vc_redist.x64.exe e instale.',
      mbInformation, MB_OK, IDOK);

  if not IsWebView2Installed() then
    if MsgBox('O Microsoft Edge WebView2 nao foi encontrado. O lunna-speak precisa dele para abrir a janela.' + #13#10 +
              'Instale o "WebView2 Runtime" da Microsoft e execute este instalador de novo.' + #13#10#13#10 +
              'Continuar mesmo assim?', mbConfirmation, MB_YESNO) = IDNO then
      Result := False;
end;
