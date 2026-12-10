package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/rpagliuca/bux/internal/banco"
)

type chaveAutor struct{}
type chaveMotivo struct{}

// comMotivo anota no contexto por que a operação foi feita (vai para o detalhe do histórico).
func comMotivo(ctx context.Context, motivo string) context.Context {
	return context.WithValue(ctx, chaveMotivo{}, motivo)
}

func motivoDe(ctx context.Context) string {
	s, _ := ctx.Value(chaveMotivo{}).(string)
	return s
}

// Autor é quem pediu a operação: o e-mail do login (ou "local", "sistema") e por onde (web, mcp, cli, sistema).
type Autor struct{ Quem, Origem string }

// ComAutor anota no contexto quem está pedindo; todo registro do histórico usa esse autor.
func ComAutor(ctx context.Context, quem, origem string) context.Context {
	return context.WithValue(ctx, chaveAutor{}, Autor{quem, origem})
}

func autorDe(ctx context.Context) Autor {
	if a, ok := ctx.Value(chaveAutor{}).(Autor); ok {
		return a
	}
	return Autor{"desconhecido", "desconhecida"}
}

// Mudancas é {campo: [antes, depois]}.
type Mudancas map[string][2]any

// Registrar grava a operação no histórico. Falha ao gravar o histórico só vai
// para o log: a operação já aconteceu.
func (a *App) Registrar(ctx context.Context, operacao, alvo, ref string, m Mudancas, detalhe string, errOp error) {
	a.RegistrarVersao(ctx, operacao, alvo, ref, m, detalhe, nil, nil, errOp)
}

// Foto é o estado de cada objeto tocado ({ref: objeto}; nil = não existe).
type Foto map[string]any

func so(ref string, v any) Foto { return Foto{ref: v} }

// Fotos guarda, no evento, os objetos antes e depois da operação: com elas dá para pôr um
// objeto na versão de qualquer evento e voltar tudo a qualquer ponto do histórico.
type Fotos struct {
	Antes  map[string]json.RawMessage `json:"antes"`
	Depois map[string]json.RawMessage `json:"depois"`
}

func bruto(f Foto) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range f {
		b, _ := json.Marshal(v)
		out[k] = b
	}
	return out
}

// RegistrarVersao é o Registrar com as fotos dos objetos antes e depois da operação.
func (a *App) RegistrarVersao(ctx context.Context, operacao, alvo, ref string, m Mudancas, detalhe string, antes, depois Foto, errOp error) {
	au := autorDe(ctx)
	e := banco.Evento{Quando: a.Agora(), Autor: au.Quem, Origem: au.Origem, Operacao: operacao, Alvo: alvo, Ref: ref, Detalhe: detalhe}
	if (antes != nil || depois != nil) && errOp == nil {
		b, _ := json.Marshal(Fotos{Antes: bruto(antes), Depois: bruto(depois)})
		e.Estado = string(b)
	}
	if n := motivoDe(ctx); n != "" {
		e.Detalhe = strings.TrimSpace(n + "\n" + e.Detalhe)
	}
	if len(m) > 0 {
		b, _ := json.Marshal(m)
		e.Mudancas = string(b)
	}
	if errOp != nil {
		e.Erro = errOp.Error()
	}
	if err := a.Banco.Registrar(e); err != nil {
		log.Printf("histórico: %v (%+v)", err, e)
	}
}

// diferencas compara os campos editáveis de duas versões de uma ocorrência.
func diferencas(antes, depois banco.Ocorrencia) Mudancas {
	m := Mudancas{}
	cmp := func(campo string, x, y any) {
		if fmt.Sprint(x) != fmt.Sprint(y) {
			m[campo] = [2]any{x, y}
		}
	}
	cmp("status", antes.Status, depois.Status)
	cmp("valor_centavos", ptr(antes.ValorCentavos), ptr(depois.ValorCentavos))
	cmp("pago_em", dia(antes.PagoEm), dia(depois.PagoEm))
	cmp("pagador", antes.Pagador, depois.Pagador)
	cmp("contrapartida", antes.Contrapartida, depois.Contrapartida)
	cmp("observacao", antes.Observacao, depois.Observacao)
	cmp("vencimento", dia(antes.Vencimento), dia(depois.Vencimento))
	cmp("data_alvo", dia(antes.DataAlvo), dia(depois.DataAlvo))
	cmp("lancamentos", antes.Lancamentos, depois.Lancamentos)
	return m
}

func ptr(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func dia(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format("2006-01-02")
}

// Historico lista os eventos, mais recentes primeiro.
// Historico lista os eventos sem as fotos (que podem ser grandes), só com quantos objetos cada um tocou.
func (a *App) Historico(f banco.FiltroHistorico) ([]banco.Evento, error) {
	l, err := a.Banco.Historico(f)
	for i := range l {
		if fo, ok := fotosDe(l[i]); ok {
			l[i].Objetos = len(fo.Depois)
		} else if l[i].Erro == "" && l[i].Mudancas != "" && (strings.HasPrefix(l[i].Operacao, "alterar_") || l[i].Operacao == "ativar_conta") {
			l[i].Objetos = 1
		}
		l[i].Estado = ""
	}
	return l, err
}
