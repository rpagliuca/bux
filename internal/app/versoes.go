package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rpagliuca/bux/internal/banco"
)

// Nada se desfaz: restaura-se uma versão. Cada evento guarda as fotos dos objetos que tocou,
// antes e depois (Fotos). Há dois níveis:
//   - versão de objeto (RestaurarVersao): põe um objeto como estava logo depois de um evento;
//   - versão global (VoltarAoPonto): põe tudo o que mudou depois de um evento como estava nele.
// As duas viram operações novas no histórico; voltar ao ponto de antes delas as reverte.

// Operações que não mudam nada (ou cujo efeito já está nas fotos de outros eventos).
var semEfeito = map[string]bool{"simular_extrato": true, "voltar_ao_ponto": true}

func (a *App) evento(id int64) (banco.Evento, error) {
	l, err := a.Banco.Historico(banco.FiltroHistorico{Antes: id + 1, Limite: 1})
	if err != nil {
		return banco.Evento{}, err
	}
	if len(l) == 0 || l[0].ID != id {
		return banco.Evento{}, banco.ErrNaoEncontrada
	}
	if l[0].Erro != "" {
		return l[0], errors.New("essa operação falhou: não gerou versão")
	}
	return l[0], nil
}

func idDaRef(ref, prefixo string) (int64, error) {
	if !strings.HasPrefix(ref, prefixo) {
		return 0, fmt.Errorf("referência inesperada %q", ref)
	}
	return strconv.ParseInt(strings.TrimPrefix(ref, prefixo), 10, 64)
}

// fotosDe lê as fotos do evento, inclusive dos formatos de antes delas existirem.
// ok=false: o evento não tem fotos (só as mudanças campo a campo, ou nada).
func fotosDe(e banco.Evento) (f Fotos, ok bool) {
	if e.Estado != "" {
		if json.Unmarshal([]byte(e.Estado), &f) == nil && (f.Antes != nil || f.Depois != nil) {
			return f, true
		}
		// Primeiro formato: só o objeto depois da operação (numa criação, antes não existia).
		f = Fotos{Depois: map[string]json.RawMessage{e.Ref: json.RawMessage(e.Estado)}}
		if strings.HasPrefix(e.Operacao, "criar_") || strings.HasPrefix(e.Operacao, "restaurar_") {
			f.Antes = map[string]json.RawMessage{e.Ref: json.RawMessage("null")}
		}
		return f, true
	}
	nulo := json.RawMessage("null")
	switch {
	case e.Operacao == "apagar_ocorrencia" && strings.Contains(e.Detalhe, prefixoEstado):
		o := e.Detalhe[strings.Index(e.Detalhe, prefixoEstado)+len(prefixoEstado):]
		return Fotos{Antes: map[string]json.RawMessage{e.Ref: json.RawMessage(o)}, Depois: map[string]json.RawMessage{e.Ref: nulo}}, true
	case e.Operacao == "lancar_transacao" && e.Detalhe != "":
		ref := fmt.Sprintf("transacao:e%d", e.ID)
		t, _ := json.Marshal(map[string]string{"texto": e.Detalhe})
		return Fotos{Antes: map[string]json.RawMessage{ref: nulo}, Depois: map[string]json.RawMessage{ref: t}}, true
	}
	return f, false
}

// versaoAntiga reconstrói os campos de um objeto logo depois do evento corte, partindo do
// estado atual e voltando as mudanças dos eventos posteriores (para eventos sem fotos).
func (a *App) versaoAntiga(ref string, corte int64, atual map[string]any) (map[string]any, error) {
	posteriores, err := a.Banco.Historico(banco.FiltroHistorico{Ref: ref, Limite: 100000})
	if err != nil {
		return nil, err
	}
	v := map[string]any{}
	for k, x := range atual {
		v[k] = x
	}
	for _, p := range posteriores { // mais recentes primeiro
		if p.ID <= corte || p.Erro != "" || p.Mudancas == "" {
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
		"contrapartida": o.Contrapartida, "observacao": o.Observacao, "vencimento": dia(o.Vencimento), "data_alvo": dia(o.DataAlvo), "lancamentos": o.Lancamentos,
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
		"ativa": c.Ativa, "ordem": c.Ordem, "modelo": c.Modelo, "pagador": c.Pagador, "tags": c.Tags, "observacoes": c.Observacoes, "teto_centavos": ptr(c.TetoCentavos),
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

func iguais(a, b any) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

// Item é uma mudança que restaurar (objeto ou ponto) faz ou faria.
type Item struct {
	Ref      string   `json:"ref"`
	Alvo     string   `json:"alvo"`
	Acao     string   `json:"acao"` // alterar, apagar, recriar
	Mudancas Mudancas `json:"mudancas,omitempty"`
}

// alvoAlterado é o que aplicar: a foto (json, "null" = não existe) ou, para eventos
// antigos sem foto, os campos reconstruídos.
type alvoAlterado struct {
	foto   json.RawMessage
	campos map[string]any
}

func ehNulo(r json.RawMessage) bool { return len(r) == 0 || string(r) == "null" }

// planejar compara o estado atual do objeto com o alvo, sem mudar nada.
func (a *App) planejar(ref string, alvo alvoAlterado) (*Item, error) {
	switch {
	case strings.HasPrefix(ref, "ocorrencia:"):
		id, err := idDaRef(ref, "ocorrencia:")
		if err != nil {
			return nil, err
		}
		atual, errA := a.Banco.Obter(id)
		existe := errA == nil
		if alvo.foto != nil && ehNulo(alvo.foto) {
			if !existe {
				return nil, nil
			}
			return &Item{ref, atual.ContaNome + " " + atual.Competencia, "apagar", diferencas(atual, banco.Ocorrencia{})}, nil
		}
		var quero map[string]any
		var nova banco.Ocorrencia
		if alvo.foto != nil {
			if err := json.Unmarshal(alvo.foto, &nova); err != nil {
				return nil, err
			}
			quero = camposOcorrencia(nova)
		} else {
			quero = alvo.campos
		}
		if !existe {
			if alvo.foto == nil {
				return nil, fmt.Errorf("%s não existe mais e o histórico antigo não guardou o objeto inteiro", ref)
			}
			return &Item{ref, nova.ContaNome + " " + nova.Competencia, "recriar", diferencas(banco.Ocorrencia{}, nova)}, nil
		}
		m := Mudancas{}
		for c, cur := range camposOcorrencia(atual) {
			if !iguais(cur, quero[c]) {
				m[c] = [2]any{cur, quero[c]}
			}
		}
		if len(m) == 0 {
			return nil, nil
		}
		return &Item{ref, atual.ContaNome + " " + atual.Competencia, "alterar", m}, nil
	case strings.HasPrefix(ref, "conta:"):
		id, err := idDaRef(ref, "conta:")
		if err != nil {
			return nil, err
		}
		atual, errA := a.Banco.ObterConta(id)
		existe := errA == nil
		if alvo.foto != nil && ehNulo(alvo.foto) {
			if !existe {
				return nil, nil
			}
			return &Item{ref, "conta " + atual.Nome, "apagar", contaMudancas(atual, banco.Conta{})}, nil
		}
		var quero map[string]any
		var nova banco.Conta
		if alvo.foto != nil {
			if err := json.Unmarshal(alvo.foto, &nova); err != nil {
				return nil, err
			}
			quero = camposConta(nova)
		} else {
			quero = alvo.campos
		}
		if !existe {
			if alvo.foto == nil {
				return nil, fmt.Errorf("%s não existe mais e o histórico antigo não guardou o objeto inteiro", ref)
			}
			return &Item{ref, "conta " + nova.Nome, "recriar", contaMudancas(banco.Conta{}, nova)}, nil
		}
		m := Mudancas{}
		for c, cur := range camposConta(atual) {
			if !iguais(cur, quero[c]) {
				m[c] = [2]any{cur, quero[c]}
			}
		}
		if len(m) == 0 {
			return nil, nil
		}
		return &Item{ref, "conta " + atual.Nome, "alterar", m}, nil
	case strings.HasPrefix(ref, "transacao:"):
		manual, _ := os.ReadFile(filepath.Join(a.Dados, ArquivoManual))
		var t struct{ Texto string }
		if !ehNulo(alvo.foto) {
			json.Unmarshal(alvo.foto, &t)
			if strings.Contains(string(manual), t.Texto) {
				return nil, nil
			}
			return &Item{ref, "transação " + primeiraLinha(t.Texto), "recriar", nil}, nil
		}
		txt, err := a.textoDaTransacao(ref)
		if err != nil || txt == "" || !strings.Contains(string(manual), txt) {
			return nil, err
		}
		return &Item{ref, "transação " + primeiraLinha(txt), "apagar", nil}, nil
	case strings.HasPrefix(ref, "arquivo:"):
		rel := strings.TrimPrefix(ref, "arquivo:")
		atual, errA := os.ReadFile(filepath.Join(a.Dados, rel))
		var quero *string
		if !ehNulo(alvo.foto) {
			var s string
			json.Unmarshal(alvo.foto, &s)
			quero = &s
		}
		switch {
		case quero == nil && errA != nil, quero != nil && errA == nil && string(atual) == *quero:
			return nil, nil
		case quero == nil:
			return &Item{ref, "arquivo " + rel, "apagar", nil}, nil
		case errA != nil:
			return &Item{ref, "arquivo " + rel, "recriar", nil}, nil
		}
		return &Item{ref, "arquivo " + rel, "alterar", nil}, nil
	}
	return nil, fmt.Errorf("não sei restaurar %q", ref)
}

func primeiraLinha(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

// textoDaTransacao acha, no histórico, o texto de uma transação livre.
func (a *App) textoDaTransacao(ref string) (string, error) {
	l, err := a.Banco.Historico(banco.FiltroHistorico{Ref: ref, Limite: 100000})
	if err != nil {
		return "", err
	}
	if len(l) == 0 && strings.HasPrefix(ref, "transacao:e") { // formato antigo: ref pelo id do evento
		id, _ := strconv.ParseInt(strings.TrimPrefix(ref, "transacao:e"), 10, 64)
		if e, err := a.evento(id); err == nil {
			l = []banco.Evento{e}
		}
	}
	for _, e := range l {
		if f, ok := fotosDe(e); ok {
			for _, m := range []map[string]json.RawMessage{f.Depois, f.Antes} {
				var t struct{ Texto string }
				if r, ok := m[ref]; ok && !ehNulo(r) && json.Unmarshal(r, &t) == nil && t.Texto != "" {
					return t.Texto, nil
				}
			}
		}
	}
	return "", nil
}

// aplicar executa o item planejado (cada mudança vira um evento próprio no histórico).
func (a *App) aplicar(ctx context.Context, it Item, alvo alvoAlterado) error {
	switch {
	case strings.HasPrefix(it.Ref, "ocorrencia:"):
		id, _ := idDaRef(it.Ref, "ocorrencia:")
		switch it.Acao {
		case "apagar":
			return a.ApagarOcorrencia(ctx, id)
		case "recriar":
			var o banco.Ocorrencia
			if err := json.Unmarshal(alvo.foto, &o); err != nil {
				return err
			}
			_, err := a.restaurarOcorrencia(ctx, o)
			return err
		}
		v := map[string]any{}
		for c, par := range it.Mudancas {
			v[c] = par[1]
		}
		muda := func(c string) *string {
			if x, ok := v[c]; ok {
				return texto(x)
			}
			return nil
		}
		alt := Alteracao{Status: muda("status"), PagoEm: muda("pago_em"), Pagador: muda("pagador"),
			Contrapartida: muda("contrapartida"), Observacao: muda("observacao"), Vencimento: muda("vencimento"), DataAlvo: muda("data_alvo"), Lancamentos: muda("lancamentos")}
		if x, ok := v["valor_centavos"]; ok {
			if x == nil {
				return fmt.Errorf("%s: nessa versão o valor era vazio; o bux não limpa valor: edite à mão", it.Alvo)
			}
			n := inteiro(x)
			alt.ValorCentavos = &n
		}
		_, err := a.AlterarOcorrencia(ctx, id, alt)
		return err
	case strings.HasPrefix(it.Ref, "conta:"):
		id, _ := idDaRef(it.Ref, "conta:")
		switch it.Acao {
		case "apagar":
			return a.ApagarConta(ctx, id)
		case "recriar":
			var c banco.Conta
			if err := json.Unmarshal(alvo.foto, &c); err != nil {
				return err
			}
			return a.recriarConta(ctx, c)
		}
		var alt AlteracaoConta
		for campo, par := range it.Mudancas {
			v := par[1]
			n := int(inteiro(v)) // nil vira 0, que limpa
			switch campo {
			case "nome":
				alt.Nome = texto(v)
			case "conta_hledger":
				alt.ContaHledger = texto(v)
			case "tags":
				alt.Tags = texto(v)
			case "observacoes":
				alt.Observacoes = texto(v)
			case "dia_vencimento":
				alt.DiaVencimento = &n
			case "dia_alvo":
				alt.DiaAlvo = &n
			case "ativa":
				b, _ := v.(bool)
				alt.Ativa = &b
			case "modelo":
				alt.Modelo = texto(v)
			case "pagador":
				alt.Pagador = texto(v)
			case "ordem":
				o := int(inteiro(v))
				alt.Ordem = &o
			case "teto_centavos":
				t := inteiro(v)
				alt.TetoCentavos = &t
			}
		}
		_, err := a.AlterarConta(ctx, id, alt)
		return err
	case strings.HasPrefix(it.Ref, "transacao:"):
		if it.Acao == "apagar" {
			txt, err := a.textoDaTransacao(it.Ref)
			if err != nil {
				return err
			}
			return a.removerTransacao(ctx, it.Ref, strings.TrimPrefix(it.Alvo, "transação "), txt)
		}
		var t struct{ Texto string }
		json.Unmarshal(alvo.foto, &t)
		return a.gravarTransacao(ctx, it.Ref, strings.TrimPrefix(it.Alvo, "transação "), t.Texto)
	case strings.HasPrefix(it.Ref, "arquivo:"):
		return a.restaurarArquivo(ctx, it.Ref, alvo.foto)
	}
	return fmt.Errorf("não sei restaurar %q", it.Ref)
}

// restaurarArquivo põe um arquivo dos dados como estava (null = apagado) e confere o journal.
func (a *App) restaurarArquivo(ctx context.Context, ref string, foto json.RawMessage) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rel := strings.TrimPrefix(ref, "arquivo:")
	caminho := filepath.Join(a.Dados, rel)
	if !strings.HasPrefix(caminho, filepath.Clean(a.Dados)+string(filepath.Separator)) || strings.Contains(rel, "..") {
		return fmt.Errorf("caminho inválido %q", rel)
	}
	var antesFoto, depoisFoto any
	antes, errA := os.ReadFile(caminho)
	if errA == nil {
		antesFoto = string(antes)
	}
	defer func() {
		a.RegistrarVersao(ctx, "restaurar_arquivo", rel, ref, nil, "", so(ref, antesFoto), so(ref, depoisFoto), err)
	}()
	if ehNulo(foto) {
		if err = os.Remove(caminho); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else {
		var s string
		if err = json.Unmarshal(foto, &s); err != nil {
			return err
		}
		depoisFoto = s
		os.MkdirAll(filepath.Dir(caminho), 0o755)
		if err = os.WriteFile(caminho, []byte(s), 0o644); err != nil {
			return err
		}
	}
	if saida, e := a.Hledger.Rodar(ctx, "check", nil); e != nil {
		if errA == nil {
			os.WriteFile(caminho, antes, 0o644)
		} else {
			os.Remove(caminho)
		}
		return fmt.Errorf("o hledger recusou o journal restaurado (nada mudou): %v %s", e, saida)
	}
	return a.commit("arquivo restaurado: " + rel)
}

// RestaurarVersao põe o objeto do evento como estava logo depois dele (num apagamento, apaga;
// para trazer de volta, restaure a versão de antes do apagamento). É uma operação nova no histórico.
func (a *App) RestaurarVersao(ctx context.Context, eventoID int64) (*Item, error) {
	e, err := a.evento(eventoID)
	if err != nil {
		return nil, err
	}
	var ref string
	var alvo alvoAlterado
	if f, ok := fotosDe(e); ok && len(f.Depois) > 0 {
		if len(f.Depois) > 1 {
			return nil, fmt.Errorf("o evento %d mexeu em %d objetos: use \"voltar tudo a este ponto\"", e.ID, len(f.Depois))
		}
		for r, foto := range f.Depois {
			ref, alvo = r, alvoAlterado{foto: foto}
		}
	} else if e.Mudancas != "" && (strings.HasPrefix(e.Ref, "ocorrencia:") || strings.HasPrefix(e.Ref, "conta:")) {
		atual, err := a.camposAtuais(e.Ref)
		if err != nil {
			return nil, err
		}
		v, err := a.versaoAntiga(e.Ref, e.ID, atual)
		if err != nil {
			return nil, err
		}
		ref, alvo = e.Ref, alvoAlterado{campos: v}
	} else {
		return nil, fmt.Errorf("%q não guarda versão para restaurar", e.Operacao)
	}
	it, err := a.planejar(ref, alvo)
	if err != nil || it == nil {
		return it, err // nil: já está nessa versão
	}
	return it, a.aplicar(comMotivo(ctx, fmt.Sprintf("restaurou a versão do evento %d", e.ID)), *it, alvo)
}

func (a *App) camposAtuais(ref string) (map[string]any, error) {
	if strings.HasPrefix(ref, "ocorrencia:") {
		id, _ := idDaRef(ref, "ocorrencia:")
		o, err := a.Banco.Obter(id)
		if err != nil {
			return nil, fmt.Errorf("a conta do mês não existe mais e o histórico antigo não guardou o objeto inteiro")
		}
		return camposOcorrencia(o), nil
	}
	id, _ := idDaRef(ref, "conta:")
	c, err := a.Banco.ObterConta(id)
	if err != nil {
		return nil, err
	}
	return camposConta(c), nil
}

// prefixoAntesDaVolta abre o detalhe de voltar_ao_ponto com o evento a que voltar para revertê-la.
const prefixoAntesDaVolta = "reverter: voltar ao evento "

// Plano é o que voltar ao ponto faz (ou faria, na simulação).
type Plano struct {
	Evento    int64     `json:"evento"`    // volta ao estado logo depois deste evento (0 = antes de tudo)
	Quando    time.Time `json:"quando"`    // quando foi esse evento
	Itens     []Item    `json:"itens"`     // o que muda
	Bloqueios []string  `json:"bloqueios"` // eventos posteriores que o bux não sabe reverter
	Feito     bool      `json:"feito"`
}

// VoltarAoPonto põe tudo o que mudou depois do evento como estava logo depois dele.
// Com simular, só diz o que faria. Recusa se algum evento posterior não tiver versão guardada.
func (a *App) VoltarAoPonto(ctx context.Context, eventoID int64, simular bool) (p Plano, err error) {
	p = Plano{Evento: eventoID, Itens: []Item{}, Bloqueios: []string{}}
	if eventoID > 0 {
		l, err := a.Banco.Historico(banco.FiltroHistorico{Antes: eventoID + 1, Limite: 1})
		if err != nil {
			return p, err
		}
		if len(l) == 0 || l[0].ID != eventoID {
			return p, banco.ErrNaoEncontrada
		}
		p.Quando = l[0].Quando
	}
	posteriores, err := a.Banco.Historico(banco.FiltroHistorico{Depois: eventoID, Limite: -1})
	if err != nil {
		return p, err
	}
	alvos := map[string]alvoAlterado{}
	var ordem []string
	antigos := map[string]bool{}
	for _, e := range posteriores {
		if e.Erro != "" || semEfeito[e.Operacao] {
			continue
		}
		if f, ok := fotosDe(e); ok && f.Antes != nil {
			refs := make([]string, 0, len(f.Antes))
			for r := range f.Antes {
				refs = append(refs, r)
			}
			sort.Strings(refs)
			for _, r := range refs {
				if _, visto := alvos[r]; !visto && !antigos[r] {
					alvos[r] = alvoAlterado{foto: f.Antes[r]}
					ordem = append(ordem, r)
				}
			}
			continue
		}
		if e.Mudancas != "" && (strings.HasPrefix(e.Operacao, "alterar_") || e.Operacao == "ativar_conta") {
			if _, visto := alvos[e.Ref]; !visto && !antigos[e.Ref] {
				antigos[e.Ref] = true
				ordem = append(ordem, e.Ref)
			}
			continue
		}
		p.Bloqueios = append(p.Bloqueios, fmt.Sprintf("evento %d (%s, %s, %s): sem versão guardada; reverta à mão", e.ID, e.Operacao, e.Alvo, e.Quando.Local().Format("02/01 15:04")))
	}
	for r := range antigos {
		atual, err := a.camposAtuais(r)
		if err != nil {
			p.Bloqueios = append(p.Bloqueios, r+": "+err.Error())
			continue
		}
		v, err := a.versaoAntiga(r, eventoID, atual)
		if err != nil {
			return p, err
		}
		alvos[r] = alvoAlterado{campos: v}
	}
	// Contas que voltam a existir antes das contas do mês; contas que somem depois delas.
	// Ocorrências apagadas antes das recriadas (a mesma conta e mês não podem coexistir).
	peso := func(r string, it *Item) int {
		conta := strings.HasPrefix(r, "conta:")
		switch {
		case conta && it.Acao != "apagar":
			return 0
		case conta:
			return 3
		case it.Acao == "apagar":
			return 1
		}
		return 2
	}
	type par struct {
		it   Item
		alvo alvoAlterado
	}
	var pares []par
	for _, r := range ordem {
		alvo, ok := alvos[r]
		if !ok {
			continue
		}
		it, err := a.planejar(r, alvo)
		if err != nil {
			p.Bloqueios = append(p.Bloqueios, r+": "+err.Error())
			continue
		}
		if it != nil {
			pares = append(pares, par{*it, alvo})
		}
	}
	sort.SliceStable(pares, func(i, j int) bool { return peso(pares[i].it.Ref, &pares[i].it) < peso(pares[j].it.Ref, &pares[j].it) })
	for _, x := range pares {
		p.Itens = append(p.Itens, x.it)
	}
	if simular {
		return p, nil
	}
	if len(p.Bloqueios) > 0 {
		return p, fmt.Errorf("não dá para voltar a esse ponto: %s", strings.Join(p.Bloqueios, "; "))
	}
	// O último evento antes desta volta: voltar a ele reverte a volta (é o "reverter esta volta").
	var antesDaVolta int64
	if l, err := a.Banco.Historico(banco.FiltroHistorico{Limite: 1}); err == nil && len(l) > 0 {
		antesDaVolta = l[0].ID
	}
	ctxVolta := ctx
	defer func() {
		resumo, _ := json.Marshal(p.Itens)
		a.Registrar(ctxVolta, "voltar_ao_ponto", fmt.Sprintf("tudo como no evento %d", eventoID), fmt.Sprintf("ponto:%d", eventoID), nil,
			fmt.Sprintf("%s%d\n%d mudança(s): %s", prefixoAntesDaVolta, antesDaVolta, len(p.Itens), resumo), err)
	}()
	ctx = comMotivo(ctx, fmt.Sprintf("voltou tudo ao ponto do evento %d", eventoID))
	for _, x := range pares {
		if err = a.aplicar(ctx, x.it, x.alvo); err != nil {
			return p, fmt.Errorf("%s: %w (o que veio antes já foi aplicado; veja o histórico)", x.it.Alvo, err)
		}
	}
	p.Feito = true
	return p, nil
}

// EventoAte é o último evento até o instante (0 se nenhum).
func (a *App) EventoAte(t time.Time) (int64, error) {
	l, err := a.Banco.Historico(banco.FiltroHistorico{Limite: -1})
	if err != nil {
		return 0, err
	}
	var id int64
	for _, e := range l {
		if !e.Quando.After(t) {
			id = e.ID
		}
	}
	return id, nil
}

// ApagarConta apaga uma conta recorrente sem lançamentos.
func (a *App) ApagarConta(ctx context.Context, id int64) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, err := a.Banco.ObterConta(id)
	ref := fmt.Sprintf("conta:%d", id)
	defer func() {
		a.RegistrarVersao(ctx, "apagar_conta", c.Nome, ref, contaMudancas(c, banco.Conta{}), "", so(ref, c), so(ref, nil), err)
	}()
	if err != nil {
		return err
	}
	if err = a.Banco.ApagarConta(id); err != nil {
		return err
	}
	return a.commit("conta apagada: " + c.Nome)
}

// recriarConta traz de volta uma conta apagada, com o mesmo id se estiver livre.
func (a *App) recriarConta(ctx context.Context, c banco.Conta) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var n banco.Conta
	defer func() {
		ref := fmt.Sprintf("conta:%d", n.ID)
		a.RegistrarVersao(ctx, "restaurar_conta", c.Nome, ref, contaMudancas(banco.Conta{}, c), "", so(ref, nil), so(ref, n), err)
	}()
	id, err := a.Banco.CriarConta(c)
	if err != nil {
		return err
	}
	if n, err = a.Banco.ObterConta(id); err != nil {
		return err
	}
	return a.commit("conta restaurada: " + c.Nome)
}
