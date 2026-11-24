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
// Build: o adaptador real fica atras da tag `malgo` (arquivos
// capture_malgo.go, a escrever) para que o build padrao, o `go vet` e o CI
// continuem sem cgo. O build de release passa `-tags malgo` com o MinGW
// presente. Ate la, e enquanto a tag nao e passada, capture_stub.go devolve
// ErrNotImplemented e o resto do app continua compilavel e testavel com o
// fake de internal/adapters/audio/fake.
//
// Contrato de tempo real, valido para qualquer implementacao:
//   - o callback do driver NUNCA pode bloquear: ele converte para float32 mono
//     16 kHz, escreve em um buffer e, se o consumidor atrasou, DESCARTA o
//     frame mais antigo e incrementa o contador de descarte;
//   - nada de alocacao no callback no caminho comum (buffers pre-alocados);
//   - a reamostragem (o dispositivo costuma entregar 44,1 ou 48 kHz) acontece
//     no callback, porque mandar 48 kHz para o pipeline quebraria o formato
//     canonico exigido pelo whisper.
package wasapi
