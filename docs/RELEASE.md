# Plano de release

Alvo: um `.exe` de instalação que funcione em Windows 10/11 x64, sem pedir
administrador. Exige na máquina o WebView2 e o runtime do Visual C++ (x64).

## 1. Artefatos

| Artefato | Conteúdo | Tamanho aprox. |
|---|---|---|
| `lunna-speak-<versão>-setup.exe` | app + `lunnactl` + `whisper-server` (variante CPU) | ~25 MB |
| `SHA256SUMS.txt` | hashes de todos os artefatos | — |
| Modelo `.bin` | **não** empacotado: baixado no primeiro uso | 466 MB / 1,5 GB |

Por que o modelo fica fora: um instalador de 500 MB a 1,5 GB é hostil, e o
download no primeiro uso já verifica SHA-256 contra o catálogo do código
([ADR-006](DECISOES.md#adr-006--modelo-small-por-padrão-gpu-pela-variante-do-binário)).
Para máquinas sem rede no momento do uso, `scripts/fetch-model.ps1` prepara o
arquivo antes.

Por que só a variante CPU vai no instalador: a aceleração é definida pelo
**pacote** do `whisper-server`, não por uma flag. Embarcar CUDA + Vulkan + CPU
triplicaria o instalador para beneficiar parte dos usuários; a UI baixa a
variante certa sob demanda.

## 2. Empacotamento: Inno Setup

[`installer/inno/lunna-speak.iss`](../installer/inno/lunna-speak.iss).

**Inno Setup em vez de NSIS, MSI ou MSIX:**

| Opção | Por que não |
|---|---|
| NSIS | igualmente capaz; a linguagem de script é mais hostil e o suporte a instalação por usuário exige mais gambiarra |
| MSI (WiX) | melhor para implantação corporativa via GPO; muito mais cerimônia para um app de usuário final, e não resolve o SmartScreen |
| MSIX / Microsoft Store | resolveria assinatura e atualização, mas o sandbox do MSIX **restringe `SendInput` global e atalhos globais** — mata a função principal |
| Só o `.exe` em um `.zip` | sem atalho, sem desinstalador, sem "iniciar com o Windows" |

**Decisões do instalador:**

- `PrivilegesRequired=lowest` — instalação **por usuário**, sem UAC. O app não
  precisa de privilégio para funcionar, e assim não se induz o usuário a rodar
  elevado sem motivo.
- `ArchitecturesAllowed=x64compatible` — o `whisper-server` distribuído é x64
  (roda em ARM64 por emulação).
- **Checagem de WebView2** em `InitializeSetup`: se não houver, avisa antes de
  instalar. Sem isso, a primeira abertura seria uma janela branca sem explicação.
- **Checagem do runtime do Visual C++**: o `whisper-server` importa
  `VCRUNTIME140`, `VCRUNTIME140_1`, `MSVCP140` e `VCOMP140`, que não vão no
  pacote. O instalador **só avisa** e indica o download. Embutir o runtime
  aumentaria o instalador e obrigaria a manter a versão dele.
- `AppMutex` — instalar por cima ou desinstalar pede para fechar o app antes.
- **Desinstalar remove binários e logs, mas preserva configuração, histórico e
  modelos.** Desinstalar não é o mesmo que querer perder o dicionário de termos
  e 1,5 GB de download. O README documenta como apagar tudo.
- Tarefas opcionais, **desmarcadas** por padrão: atalho na área de trabalho e
  iniciar com o Windows.
- `SetupIconFile` — o instalador usa a marca do app, não o ícone padrão do
  Inno. **Não verificado fora do Windows:** o `.ico` guarda as imagens em PNG
  e não foi possível confirmar que o ISCC aceita entradas PNG-comprimidas. Se
  recusar, o passo falha no release e a saída é apagar a linha
  ([ADR-015](DECISOES.md#adr-015--ícone-manifest-e-metadados-num-syso-commitado)).

### Recursos do executável

O `.exe` carrega ícone, manifest e metadados de versão, vindos de
`cmd/lunna-speak/resource_windows_amd64.syso`, que é **commitado**. O
`build.ps1` o regera com a versão real **somente quando `-Version` vem
explícito** — o que o `release.yml` sempre faz. Então:

| build | metadados |
|---|---|
| `scripts\build.ps1` (dia a dia) | `0.0.0.0`, e a árvore fica limpa |
| `scripts\build.ps1 -Version 1.2.3` (release) | `1.2.3.0`, e o `.syso` aparece modificado |

Ver o arquivo modificado depois de um release **é esperado**; no CI ele é
descartado com o container. Regerar à mão:

```bash
node scripts/make-icon.mjs
go run github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.7.0 \
  -64 -o cmd/lunna-speak/resource_windows_amd64.syso assets/windows/versioninfo.json
```

O manifest não é enfeite: sem ele o processo é DPI-unaware e o Windows estica
a janela em telas acima de 100% de escala. Ver
[ADR-015](DECISOES.md#adr-015--ícone-manifest-e-metadados-num-syso-commitado).

## 3. SmartScreen: o problema e o que dá para fazer

Um `.exe` sem assinatura de código **vai** acionar o
*Windows Defender SmartScreen* na primeira execução: "O Windows protegeu seu
PC". Não existe truque que remova esse aviso sem certificado. O que existe é
ser honesto e facilitar a verificação.

**O que de fato resolve, e o custo:**

| Caminho | Efeito | Custo |
|---|---|---|
| Certificado **EV** de assinatura de código | reputação **imediata**: sem aviso desde o primeiro download | ~US$ 300–600/ano + token de hardware |
| Certificado **OV** | o aviso continua até acumular reputação (semanas/meses de downloads) | ~US$ 100–200/ano |
| **Azure Trusted Signing** | assinatura gerenciada, mais barata; exige identidade verificada (empresa com 3+ anos, ou pessoa física em regiões suportadas) | ~US$ 10/mês |
| Sem assinatura | aviso em todo download novo | zero |

**Decisão para este projeto:** sem assinatura, com mitigação explícita. É um
projeto de portfólio; pagar por certificado não se justifica, e **esconder** o
problema seria pior que documentá-lo.

**Mitigações que estão no plano:**

1. **Publicar os hashes.** O workflow de release calcula `SHA256SUMS.txt` e o
   anexa. O corpo da release traz o comando de verificação:

   ```powershell
   Get-FileHash .\lunna-speak-1.0.0-setup.exe -Algorithm SHA256
   ```

2. **Explicar o aviso no README e na página da release**, com o passo exato
   ("Mais informações" → "Executar assim mesmo") e por que ele aparece. Um
   usuário que entende o aviso corre menos risco que um que aprendeu a
   ignorá-lo.
3. **Preencher os metadados do executável** (`FileDescription`,
   `CompanyName`, `ProductVersion`) via manifesto do Wails: um binário sem
   metadados parece mais suspeito para heurísticas e para o usuário.
4. **Build reprodutível na medida do possível** — `-trimpath`, `-ldflags "-s -w"`
   e versão/commit injetados no link time, nunca hardcoded.
5. **Submeter o artefato à análise da Microsoft** quando houver falso positivo
   de antivírus (acontece com apps que usam `SendInput` e capturam áudio).
6. **Deixar o caminho de código aberto visível** — quem desconfia pode compilar
   com `scripts/build.ps1`.

Se o projeto virar algo mais que portfólio, o caminho é Azure Trusted Signing;
está registrado como questão aberta em [`RISCOS.md`](RISCOS.md).

## 4. Pipeline de release

[`.github/workflows/release.yml`](../.github/workflows/release.yml), disparado
por tag `v*` (ou manualmente).

```
tag v1.2.3
  → testes
  → scripts/build.ps1 -Wails -Malgo -Version 1.2.3   (janela e microfone)
  → conferência do executável (tags, DLLs, `-version`)
  → scripts/fetch-whisper-server.ps1 -Variant cpu   (v1.9.2, hash conferido)
  → scripts/package.ps1                (ISCC → dist/installer)
  → SHA256SUMS.txt
  → upload-artifact + release em DRAFT
```

A release sai como **rascunho** de propósito: o checklist manual de
[`TESTES.md`](TESTES.md#2-o-que-exige-teste-manual-no-windows) roda sobre o
instalador gerado antes de publicar. Automatizar a publicação significaria
publicar sem ter aberto o app.

**Versionamento:** SemVer a partir das tags git. `version` e `commit` entram por
`-ldflags -X`, aparecem em `lunna-speak -version`, em `lunnactl doctor` e no
`Handshake()` da UI.

## 5. Atualização

**Decisão: atualização opcional, com verificação manual por padrão.**

O app consulta a API de releases do GitHub **quando o usuário clica em
"verificar atualizações"**, compara com a versão local, e abre a página da
release no navegador. Não baixa nem instala nada sozinho.

| Opção | Por que não (agora) |
|---|---|
| Atualizador automático em background | um app que escreve no próprio diretório de instalação é alvo de antivírus e precisa de elevação ou de um serviço; e atualização silenciosa de um app que injeta teclas no sistema merece consentimento explícito |
| Winget | boa ideia **depois**: exige manifesto no `winget-pkgs`, que por sua vez pede instalador estável e, de preferência, assinado |
| Chocolatey / Scoop | público menor que o do app; vale como extra, não como caminho principal |

Checagem de versão **desligada por padrão**: um app offline por princípio não
deve fazer requisição de rede sem o usuário pedir. A exceção (download de
modelo) é explícita e verificável.

Quando a atualização automática fizer sentido, o caminho menos arriscado é
**delegar ao instalador**: baixar o `-setup.exe` novo, conferir o SHA-256 contra
`SHA256SUMS.txt` da release, e executá-lo em modo silencioso
(`/SILENT /NORESTART`), que é o que o Inno Setup já sabe fazer — sem escrever um
atualizador próprio.

## 6. Checklist de release

```
[ ] CHANGELOG atualizado
[ ] scripts/check.ps1 -Race verde
[ ] scripts/update-model-hashes.ps1 rodado se os pesos mudaram
[ ] versão do whisper.cpp fixada em fetch-whisper-server.ps1, com hash em KnownHashes
[ ] tag vX.Y.Z criada e enviada
[ ] workflow de release concluído, release em rascunho
[ ] checklist manual de TESTES.md executado sobre o instalador gerado
[ ] SHA256SUMS.txt conferido contra o artefato baixado
[ ] corpo da release com a explicação do SmartScreen
[ ] publicar
```
