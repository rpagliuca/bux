package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rpagliuca/bux/internal/banco"
)

// Atualizações não se desfazem: restaura-se uma versão. Só criações (lançamentos,
// contas, transações, agenda gerada) têm "desfazer", e apagamentos têm "restaurar".

// Operações cujo evento marca uma versão de um objeto (ocorrência ou conta).
var operacoesDeVersao = map[string]bool{
	"alterar_ocorrencia": true, "criar_ocorrencia": true, "restaurar_ocorrencia": true,
	"alterar_conta": true, "criar_conta": true, "ativar_conta": true,
}

// Operações de criação, que podem ser desfeitas.
var operacoesDesfaziveis = map[string]bool{
	"criar_ocorrencia": true, "criar_conta": true, "lancar_transacao": true, "gerar_mes": true,
}

func (a *App) evento(id int64) (banco.Evento, error) {
	l, err := a.Banco.Historico(banco.FiltroHistorico{Antes: id + 1, Limite: 1})
	if err != nil {
		return banco.Evento{}, err
	}
	if len(l) == 0 || l[0].ID != id {
		return banco.Evento{}, banco.ErrNaoEncontrada
	}
	if l[0].Erro != "" {
		return l[0], errors.New("essa operação falhou: não gerou versão nem criou nada")
	}
	return l[0], nil
}

func idDaRef(ref, prefixo string) (int64, error) {
	if !strings.HasPrefix(ref, prefixo) {
		return 0, fmt.Errorf("referência inesperada %q", ref)
	}
	return strconv.ParseInt(strings.TrimPrefix(ref, prefixo), 10, 64)
}

// versao reconstrói os campos do objeto logo depois do evento: usa a versão guardada no
// evento ou, para eventos antigos, parte do estado atual e volta as mudanças posteriores.
func (a *App) versao(e banco.Evento, atual map[string]any, deEstado func(string) (map[string]any, error)) (map[string]any, error) {
	if e.Estado != "" {
		return deEstado(e.Estado)
	}
	posteriores, err := a.Banco.Historico(banco.FiltroHistorico{Ref: e.Ref, Limite: 100000})
	if err != nil {
		return nil, err
	}
	v := map[string]any{}
	for k, x := range atual {
		v[k] = x
	}
	for _, p := range posteriores { // mais recentes primeiro
		if p.ID <= e.ID || p.Erro != "" || p.Mudancas == "" {
			continue
		}
		var m map[string][2]any
		if err := json.Unmarshal([]byte(p.Mudancas), &m); err != nil {
			return nil, err
		}
		for campo, par := range m {
			v[campo] = par[0]
		}
	}
	return v, nil
}

// normal deixa os valores no formato do JSON (números como float64), para comparar e converter.
func normal(m map[string]any) map[string]any {
	b, _ := json.Marshal(m)
	var out map[string]any
	json.Unmarshal(b, &out)
	return out
}

func camposOcorrencia(o banco.Ocorrencia) map[string]any {
	return normal(map[string]any{
		"status": o.Status, "valor_centavos": ptr(o.ValorCentavos), "pago_em": dia(o.PagoEm), "pagador": o.Pagador,
		"contrapartida": o.Contrapartida, "observacao": o.Observacao, "vencimento": dia(o.Vencimento), "data_alvo": dia(o.DataAlvo),
	})
}

func camposConta(c banco.Conta) map[string]any {
	n := func(p *int) any {
		if p == nil {
			return nil
		}
		return *p
	}
	return normal(map[string]any{
		"nome": c.Nome, "conta_hledger": c.ContaHledger, "dia_vencimento": n(c.DiaVencimento), "dia_alvo": n(c.DiaAlvo),
		"ativa": c.Ativa, "tags": c.Tags, "observacoes": c.Observacoes, "teto_centavos": ptr(c.TetoCentavos),
	})
}

func texto(v any) *string {
	s := ""
	if v != nil {
		s = fmt.Sprint(v)
	}
	return &s
}

func inteiro(v any) int64 {
	f, _ := v.(float64)
	return int64(f)
}

// RestaurarVersao põe o objeto do evento (conta do mês ou conta recorrente) de volta como
// estava logo depois dele. É uma alteração nova no histórico; nada do que veio depois se perde.
// Num apagamento, recria a conta do mês apagada.
func (a *App) RestaurarVersao(ctx context.Context, eventoID int64) (string, error) {
	e, err := a.evento(eventoID)
	if err != nil {
		return "", err
	}
	ctx = comMotivo(ctx, fmt.Sprintf("restaurou a versão do evento %d", e.ID))
	if e.Operacao == "apagar_ocorrencia" {
		i := strings.Index(e.Detalhe, prefixoEstado)
		if i < 0 {
			return "", errors.New("esse apagamento é de antes do bux guardar o estado; não dá para restaurar")
		}
		var o banco.Ocorrencia
		if err := json.Unmarshal([]byte(e.Detalhe[i+len(prefixoEstado):]), &o); err != nil {
			return "", err
		}
		n, err := a.restaurarOcorrencia(ctx, o)
		return fmt.Sprintf("%s %s restaurada", n.ContaNome, n.Competencia), err
	}
	if !operacoesDeVersao[e.Operacao] {
		return "", fmt.Errorf("%q não marca uma versão para restaurar", e.Operacao)
	}
	if strings.HasPrefix(e.Ref, "ocorrencia:") {
		id, err := idDaRef(e.Ref, "ocorrencia:")
		if err != nil {
			return "", err
		}
		atual, err := a.Banco.Obter(id)
		if err != nil {
			return "", fmt.Errorf("a conta do mês não existe mais (foi apagada?): restaure o apagamento primeiro")
		}
		v, err := a.versao(e, camposOcorrencia(atual), func(s string) (map[string]any, error) {
			var o banco.Ocorrencia
			err := json.Unmarshal([]byte(s), &o)
			return camposOcorrencia(o), err
		})
		if err != nil {
			return "", err
		}
		// Só os campos que diferem do atual: mandar o resto de novo dispararia regras
		// (como preencher "pago em" com hoje ao reenviar o status pago).
		cur := camposOcorrencia(atual)
		muda := func(c string) *string {
			if fmt.Sprint(v[c]) == fmt.Sprint(cur[c]) {
				return nil
			}
			return texto(v[c])
		}
		alt := Alteracao{Status: muda("status"), PagoEm: muda("pago_em"), Pagador: muda("pagador"),
			Contrapartida: muda("contrapartida"), Observacao: muda("observacao"), Vencimento: muda("vencimento"), DataAlvo: muda("data_alvo")}
		if fmt.Sprint(v["valor_centavos"]) != fmt.Sprint(cur["valor_centavos"]) {
			if v["valor_centavos"] == nil {
				return "", errors.New("nessa versão o valor era vazio; o bux não limpa valor: edite à mão")
			}
			n := inteiro(v["valor_centavos"])
			alt.ValorCentavos = &n
		}
		o, err := a.AlterarOcorrencia(ctx, id, alt)
		return fmt.Sprintf("%s %s restaurada", o.ContaNome, o.Competencia), err
	}
	id, err := idDaRef(e.Ref, "conta:")
	if err != nil {
		return "", err
	}
	atual, err := a.Banco.ObterConta(id)
	if err != nil {
		return "", err
	}
	v, err := a.versao(e, camposConta(atual), func(s string) (map[string]any, error) {
		var c banco.Conta
		err := json.Unmarshal([]byte(s), &c)
		return camposConta(c), err
	})
	if err != nil {
		return "", err
	}
	dia := func(x any) *int { n := int(inteiro(x)); return &n } // nil vira 0, que limpa
	teto := inteiro(v["teto_centavos"])
	ativa, _ := v["ativa"].(bool)
	c, err := a.AlterarConta(ctx, id, AlteracaoConta{Nome: texto(v["nome"]), ContaHledger: texto(v["conta_hledger"]), DiaVencimento: dia(v["dia_vencimento"]),
		DiaAlvo: dia(v["dia_alvo"]), Ativa: &ativa, Tags: texto(v["tags"]), Observacoes: texto(v["observacoes"]), TetoCentavos: &teto})
	return "conta " + c.Nome + " restaurada", err
}

// DesfazerCriacao desfaz uma criação: apaga o lançamento, a conta (se não tiver lançamentos),
// a transação livre ou a agenda gerada (só o que ainda não foi pago).
func (a *App) DesfazerCriacao(ctx context.Context, eventoID int64) (string, error) {
	e, err := a.evento(eventoID)
	if err != nil {
		return "", err
	}
	if !operacoesDesfaziveis[e.Operacao] {
		return "", fmt.Errorf("%q não é uma criação: para alterações, restaure uma versão", e.Operacao)
	}
	ctx = comMotivo(ctx, fmt.Sprintf("desfez o evento %d", e.ID))
	switch e.Operacao {
	case "criar_ocorrencia":
		id, err := idDaRef(e.Ref, "ocorrencia:")
		if err != nil {
			return "", err
		}
		return e.Alvo + " apagada", a.ApagarOcorrencia(ctx, id)
	case "criar_conta":
		id, err := idDaRef(e.Ref, "conta:")
		if err != nil {
			return "", err
		}
		return "conta " + e.Alvo + " apagada", a.ApagarConta(ctx, id)
	case "gerar_mes":
		c := strings.TrimPrefix(e.Ref, "mes:")
		n, err := a.DesfazerGeracao(ctx, c)
		return fmt.Sprintf("%d ocorrência(s) gerada(s) e não paga(s) de %s apagada(s)", n, c), err
	default: // lancar_transacao
		return "transação removida", a.removerTransacao(ctx, e)
	}
}

// ApagarConta apaga uma conta recorrente sem lançamentos.
func (a *App) ApagarConta(ctx context.Context, id int64) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, err := a.Banco.ObterConta(id)
	defer func() {
		a.Registrar(ctx, "apagar_conta", c.Nome, fmt.Sprintf("conta:%d", id), contaMudancas(c, banco.Conta{}), "", err)
	}()
	if err != nil {
		return err
	}
	if err = a.Banco.ApagarConta(id); err != nil {
		return err
	}
	return a.commit("conta apagada: " + c.Nome)
}

func (a *App) removerTransacao(ctx context.Context, e banco.Evento) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() { a.Registrar(ctx, "desfazer_transacao", e.Alvo, e.Ref, nil, e.Detalhe, err) }()
	arq := filepath.Join(a.Dados, ArquivoManual)
	antes, err := os.ReadFile(arq)
	if err != nil {
		return err
	}
	if e.Detalhe == "" || !strings.Contains(string(antes), e.Detalhe) {
		return fmt.Errorf("a transação não está mais igual em %s (editada ou já removida); remova à mão", ArquivoManual)
	}
	depois := strings.Replace(string(antes), e.Detalhe, "", 1)
	if err = os.WriteFile(arq, []byte(depois), 0o644); err != nil {
		return err
	}
	if saida, e2 := a.Hledger.Rodar(ctx, "check", nil); e2 != nil {
		os.WriteFile(arq, antes, 0o644)
		return fmt.Errorf("o hledger recusou o journal sem a transação (nada mudou): %v %s", e2, saida)
	}
	return a.commit("transação removida: " + e.Alvo)
}
