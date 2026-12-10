// Package servidor expõe a API JSON do bux em /api/ e o frontend no resto.
// Escuta só em loopback: não há login.
package servidor

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rpagliuca/bux/internal/app"
	"github.com/rpagliuca/bux/internal/banco"
)

// Novo devolve o handler com a API e o frontend.
func Novo(a *app.App, frontend http.Handler) http.Handler {
	s := &servidor{a: a}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/ocorrencias", s.ocorrencias)
	mux.HandleFunc("PATCH /api/ocorrencias/{id}", s.alterar)
	mux.HandleFunc("POST /api/meses/{competencia}", s.gerarMes)
	mux.HandleFunc("GET /api/historico", s.historico)
	mux.HandleFunc("DELETE /api/meses/{competencia}/geradas", s.desfazer)
	mux.HandleFunc("GET /api/meses/{competencia}/resumo", s.resumo)
	mux.HandleFunc("GET /api/contas", s.contas)
	mux.HandleFunc("PATCH /api/contas/{id}", s.alterarConta)
	mux.HandleFunc("GET /api/relatorio", s.relatorio)
	mux.HandleFunc("GET /api/series", s.series)
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/conciliacao", s.conciliacao)
	mux.Handle("/", frontend)
	return mux
}

type servidor struct{ a *app.App }

func responder(w http.ResponseWriter, codigo int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(codigo)
	json.NewEncoder(w).Encode(v)
}

func falhar(w http.ResponseWriter, err error) {
	codigo := http.StatusBadRequest
	if errors.Is(err, banco.ErrNaoEncontrada) {
		codigo = http.StatusNotFound
	}
	responder(w, codigo, map[string]string{"erro": err.Error()})
}

// OcorrenciaJSON é a ocorrência como a API devolve.
type OcorrenciaJSON struct {
	ID            int64   `json:"id"`
	ContaID       int64   `json:"conta_id"`
	Conta         string  `json:"conta"`
	ContaHledger  string  `json:"conta_hledger"`
	Competencia   string  `json:"competencia"`
	Vencimento    *string `json:"vencimento"`
	DataAlvo      *string `json:"data_alvo"`
	ValorCentavos *int64  `json:"valor_centavos"`
	Status        string  `json:"status"`
	Pagador       string  `json:"pagador"`
	Contrapartida string  `json:"contrapartida"`
	Situacao      string  `json:"situacao_original"`
	PagoEm        *string `json:"pago_em"`
	Origem        string  `json:"origem"`
	Observacao    string  `json:"observacao"`
}

func data(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

// ParaJSON converte a ocorrência.
func ParaJSON(o banco.Ocorrencia) OcorrenciaJSON {
	return OcorrenciaJSON{ID: o.ID, ContaID: o.ContaID, Conta: o.ContaNome, ContaHledger: o.ContaHledger, Competencia: o.Competencia,
		Vencimento: data(o.Vencimento), DataAlvo: data(o.DataAlvo), ValorCentavos: o.ValorCentavos, Status: o.Status,
		Pagador: o.Pagador, Contrapartida: o.Contrapartida, Situacao: o.SituacaoOriginal, PagoEm: data(o.PagoEm),
		Origem: o.Origem, Observacao: o.Observacao}
}

func (s *servidor) ocorrencias(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := banco.Filtro{De: q.Get("de"), Ate: q.Get("ate"), Conta: q.Get("conta")}
	if st := q.Get("status"); st != "" {
		f.Status = strings.Split(st, ",")
	}
	l, err := s.a.Banco.Ocorrencias(f)
	if err != nil {
		falhar(w, err)
		return
	}
	out := make([]OcorrenciaJSON, 0, len(l))
	for _, o := range l {
		out = append(out, ParaJSON(o))
	}
	responder(w, http.StatusOK, out)
}

func (s *servidor) alterar(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		falhar(w, err)
		return
	}
	var alt app.Alteracao
	if err := json.NewDecoder(r.Body).Decode(&alt); err != nil {
		falhar(w, err)
		return
	}
	o, err := s.a.AlterarOcorrencia(ctx(r), id, alt)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, ParaJSON(o))
}

func (s *servidor) gerarMes(w http.ResponseWriter, r *http.Request) {
	criadas, err := s.a.GerarMes(ctx(r), r.PathValue("competencia"))
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, map[string]int{"criadas": len(criadas)})
}

func (s *servidor) resumo(w http.ResponseWriter, r *http.Request) {
	res, err := s.a.ResumoDoMes(r.PathValue("competencia"), time.Now().UTC().Truncate(24*time.Hour))
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, res)
}

func (s *servidor) contas(w http.ResponseWriter, r *http.Request) {
	l, err := s.a.Banco.Contas()
	if err != nil {
		falhar(w, err)
		return
	}
	type contaJSON struct {
		ID            int64  `json:"id"`
		Nome          string `json:"nome"`
		ContaHledger  string `json:"conta_hledger"`
		DiaVencimento *int   `json:"dia_vencimento"`
		DiaAlvo       *int   `json:"dia_alvo"`
		Ativa         bool   `json:"ativa"`
		Tags          string `json:"tags"`
	}
	out := []contaJSON{}
	for _, c := range l {
		out = append(out, contaJSON{c.ID, c.Nome, c.ContaHledger, c.DiaVencimento, c.DiaAlvo, c.Ativa, c.Tags})
	}
	responder(w, http.StatusOK, out)
}

func (s *servidor) alterarConta(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		falhar(w, err)
		return
	}
	var in struct {
		Ativa *bool `json:"ativa"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Ativa == nil {
		falhar(w, errors.New("informe ativa"))
		return
	}
	if err := s.a.AtivarConta(ctx(r), id, *in.Ativa); err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, map[string]bool{"ativa": *in.Ativa})
}

// Dividir separa a linha de argumentos respeitando aspas simples e duplas.
func Dividir(s string) []string {
	var out []string
	var atual strings.Builder
	aspas := rune(0)
	tem := false
	for _, c := range s {
		switch {
		case aspas != 0 && c == aspas:
			aspas = 0
		case aspas == 0 && (c == '"' || c == '\''):
			aspas, tem = c, true
		case aspas == 0 && (c == ' ' || c == '\t'):
			if tem {
				out = append(out, atual.String())
				atual.Reset()
				tem = false
			}
		default:
			atual.WriteRune(c)
			tem = true
		}
	}
	if tem {
		out = append(out, atual.String())
	}
	return out
}

func (s *servidor) relatorio(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	saida, err := s.a.Hledger.Rodar(r.Context(), q.Get("comando"), Dividir(q.Get("args")))
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, map[string]string{"saida": saida})
}

func (s *servidor) series(w http.ResponseWriter, r *http.Request) {
	res, err := s.a.Hledger.SeriesDe(r.Context(), Dividir(r.URL.Query().Get("args")))
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, res)
}

func (s *servidor) status(w http.ResponseWriter, r *http.Request) {
	responder(w, http.StatusOK, map[string]any{"dados": s.a.Dados, "git": s.a.Git, "status_validos": banco.StatusValidos})
}

func (s *servidor) conciliacao(w http.ResponseWriter, r *http.Request) {
	tol, _ := strconv.Atoi(r.URL.Query().Get("tolerancia"))
	if tol <= 0 {
		tol = 7
	}
	c, err := s.a.Conciliar(r.Context(), r.URL.Query().Get("desde"), tol)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, c)
}

func (s *servidor) desfazer(w http.ResponseWriter, r *http.Request) {
	n, err := s.a.DesfazerGeracao(ctx(r), r.PathValue("competencia"))
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, map[string]int64{"apagadas": n})
}

// ctx anota quem pediu: o e-mail posto pelo login, ou "local" no endereço sem login.
func ctx(r *http.Request) context.Context {
	quem := r.Header.Get("X-Bux-Email")
	if quem == "" {
		quem = "local"
	}
	return app.ComAutor(r.Context(), quem, "web")
}

func (s *servidor) historico(w http.ResponseWriter, r *http.Request) {
	f := banco.FiltroHistorico{Ref: r.URL.Query().Get("ref")}
	f.Limite, _ = strconv.Atoi(r.URL.Query().Get("limite"))
	f.Antes, _ = strconv.ParseInt(r.URL.Query().Get("antes"), 10, 64)
	l, err := s.a.Historico(f)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, l)
}
