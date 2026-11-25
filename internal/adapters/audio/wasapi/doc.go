// Package wasapi captura o microfone no Windows.
//
// DECISAO (ver docs/DECISOES.md, ADR-003): esta e a UNICA parte do projeto que
// aceita cgo. A captura de audio exige callbacks em tempo real do driver, e
// reimplementar WASAPI/COM em Go puro seria o maior risco do projeto por
// pouquissimo ganho.
//
// Biblioteca escolhida: github.com/gen2brain/malgo (binding de miniaudio).
// Alternativas consideradas e por que nao:
//   - github.com/gordonklaus/portaudio: exige PortAudio instalado na maquina
//     do usuario; inviavel para um instalador de clique unico;
//   - WASAPI direto via golang.org/x/sys/windows: tecnicamente possivel
//     (COM + IAudioClient), mas e codigo de alto risco com pouco retorno;
//   - github.com/ebitengine/oto: focado em PLAYBACK, nao em captura.
//
// Build: o adaptador real fica em capture_malgo.go, atras da tag `malgo`,
// para que o build padrao, o `go vet` e o desenvolvimento em Linux continuem
// sem cgo. O build de release passa `-tags malgo` com o MinGW presente. Sem a
// tag, capture_stub.go devolve ErrNotImplemented e o app segue compilavel e
// testavel com o fake de internal/adapters/audio/fake.
//
// O adaptador real NAO depende de hardware para ser testado: o miniaudio tem
// um backend nulo, que simula um dispositivo e entrega silencio. O CI usa isso
// para EXECUTAR a captura num runner Linux sem placa de som (job `audio` em
// .github/workflows/ci.yml). Ver capture_malgo_test.go.
//
// Contrato de tempo real, valido para qualquer implementacao:
//   - o callback do driver NUNCA pode bloquear: ele converte para float32 mono
//     16 kHz, escreve em um buffer e, se o consumidor atrasou, DESCARTA o
//     frame mais antigo e incrementa o contador de descarte;
//   - nada de alocacao no callback para trabalho INTERMEDIARIO: downmix,
//     reamostragem e acumulacao usam buffers pre-alocados com folga, porque
//     crescer um slice dentro do callback de audio e o que se quer evitar. O
//     slice de cada Frame, por outro lado, E alocado na hora, e tem de ser: o
//     contrato de domain.Frame diz que as amostras passam a pertencer ao
//     consumidor, entao reaproveitar o buffer entregaria audio que ainda vai
//     mudar. Sao 320 float32 a cada 20 ms, ~64 KB/s -- irrelevante para o
//     alocador do Go e barato frente ao risco;
//   - a reamostragem (o dispositivo costuma entregar 44,1 ou 48 kHz) acontece
//     no callback, porque mandar 48 kHz para o pipeline quebraria o formato
//     canonico exigido pelo whisper.
package wasapi
