# lunna-speak

Ditado por voz offline em português do Brasil para Windows: fale e o texto é colado onde o cursor estiver, 100% local, sem enviar áudio para a nuvem.

> **Status:** em planejamento

<!-- Espaço para o GIF de demonstração
![Demonstração](docs/demo.gif)
-->

## Como vai funcionar

1. **Atalho** — você pressiona um atalho global e começa a falar.
2. **Fala** — o áudio do microfone é transcrito localmente pelo whisper.cpp, sem sair da máquina.
3. **Texto colado** — ao soltar o atalho, o texto transcrito é inserido automaticamente no campo/aplicativo em foco.

## Stack

- **Linguagem:** Go
- **UI desktop:** [Wails](https://wails.io/)
- **Transcrição:** [whisper.cpp](https://github.com/ggerganov/whisper.cpp) (modelos locais)
- **Plataforma:** Windows

## Roadmap

- [ ] Decisões de arquitetura e definição do MVP
- [ ] Núcleo em linha de comando (microfone -> whisper-server -> texto)
- [ ] Integração com o Windows (atalho global e inserção de texto)
- [ ] UI com Wails (bandeja, configurações, seleção de modelo)
- [ ] Empacotamento e instalador para Windows
- [ ] GIF de demonstração no README

## Licença

Distribuído sob a licença MIT. Veja [LICENSE](LICENSE) para mais detalhes.
