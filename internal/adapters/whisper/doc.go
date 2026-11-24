// Package whisper fala com o whisper.cpp atraves do binario `whisper-server`
// executado como processo filho e consultado por HTTP em loopback.
//
// Por que sidecar HTTP e nao cgo (ver docs/DECISOES.md, ADR-002):
//   - zero cgo no modulo principal: `go build` cruzado e CI simples;
//   - o binario oficial ja traz as variantes de aceleracao (CPU, CUDA, Vulkan),
//     entao trocar de GPU e trocar de executavel, nao recompilar;
//   - um crash do motor derruba o processo filho, nao o app: o supervisor
//     reinicia e o usuario perde um ditado, nao a sessao.
//
// Custo aceito: ~1 ms de serializacao HTTP por ditado (irrelevante diante de
// centenas de ms de inferencia) e a complexidade de supervisionar um processo.
//
// Protocolo: o whisper-server expoe POST /inference com multipart/form-data
// (campo "file" com um WAV) e GET /health. Os campos usados estao em
// client.go; a conversao float32 -> WAV PCM 16 bits esta em wav.go.
package whisper
