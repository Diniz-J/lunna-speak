// Package ports declara os contratos entre os servicos de aplicacao e o mundo
// externo (Windows, whisper.cpp, SQLite, rede, UI).
//
// Regra: ports importa apenas domain e a biblioteca padrao. Nenhum adaptador
// importa outro adaptador. Toda operacao que pode bloquear recebe
// context.Context como primeiro parametro, e todo erro e retornado — o
// projeto nao usa panic fora de inicializacao de programa.
package ports
