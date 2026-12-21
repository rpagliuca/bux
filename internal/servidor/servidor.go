// Package servidor expõe a API JSON do bux em /api/ e o frontend no resto.
// Escuta só em loopback: não há login.
package servidor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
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
	mux.HandleFunc("POST /api/ocorrencias", s.criarOcorrencia)
	mux.HandleFunc("DELETE /api/ocorrencias/{id}", s.apagarOcorrencia)
	mux.HandleFunc("GET /api/ocorrencias/{id}/anexos", s.anexos)
	mux.HandleFunc("POST /api/ocorrencias/{id}/anexos", s.anexar)
	mux.HandleFunc("GET /api/ocorrencias/{id}/anexos/{nome}", s.baixarAnexo)
	mux.HandleFunc("DELETE /api/ocorrencias/{id}/anexos/{nome}", s.removerAnexo)
	mux.HandleFunc("POST /api/contas", s.criarConta)
	mux.HandleFunc("POST /api/historico/ponto", s.voltarAoPonto)
	mux.HandleFunc("POST /api/historico/{id}/restaurar", s.restaurarVersao)
	mux.HandleFunc("GET /api/contas-hledger", s.contasHledger)
	mux.HandleFunc("GET /api/extratos/regras", s.regras)
	mux.HandleFunc("GET /api/meses", s.meses)
	mux.HandleFunc("GET /api/eu", s.eu)
	mux.HandleFunc("POST /api/transacoes", s.lancarTransacao)
	mux.HandleFunc("POST /api/conciliacao/baixa", s.baixa)
	mux.HandleFunc("POST /api/extratos", s.importarExtrato)
	mux.HandleFunc("POST /api/meses/{competencia}", s.gerarMes)
	mux.HandleFunc("GET /api/historico", s.historico)
	mux.HandleFunc("DELETE /api/meses/{competencia}/geradas", s.desfazer)
	mux.HandleFunc("GET /api/meses/{competencia}/resumo", s.resumo)
	mux.HandleFunc("GET /api/contas", s.contas)
	mux.HandleFunc("PATCH /api/contas/{id}", s.alterarConta)
	mux.HandleFunc("DELETE /api/contas/{id}", s.apagarConta)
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
	ContaTeto     *int64  `json:"conta_teto"`
	ContaOrdem    int     `json:"conta_ordem"`
	ContaModelo   string  `json:"conta_modelo"`
	ContaAtiva    bool    `json:"conta_ativa"`
	Lancamentos   string  `json:"lancamentos"`
	// ContaObservacoes são as observações da conta recorrente (instruções de pagamento).
	ContaObservacoes string   `json:"conta_observacoes,omitempty"`
	Anexos           []string `json:"anexos,omitempty"`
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
		Origem: o.Origem, Observacao: o.Observacao, ContaTeto: o.ContaTeto, ContaOrdem: o.ContaOrdem, ContaModelo: o.ContaModelo, ContaAtiva: o.ContaAtiva, ContaObservacoes: o.ContaObservacoes, Lancamentos: o.Lancamentos}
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
	anexos := s.a.TodosOsAnexos()
	out := make([]OcorrenciaJSON, 0, len(l))
	for _, o := range l {
		j := ParaJSON(o)
		j.Anexos = anexos[o.ID]
		out = append(out, j)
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
	j := ParaJSON(o)
	j.Anexos, _ = s.a.Anexos(o.ID)
	responder(w, http.StatusOK, j)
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
	res, err := s.a.ResumoDoMes(r.PathValue("competencia"), s.a.Hoje())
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
	out := []ContaJSON{}
	for _, c := range l {
		out = append(out, ContaParaJSON(c))
	}
	responder(w, http.StatusOK, out)
}

func (s *servidor) alterarConta(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		falhar(w, err)
		return
	}
	var alt app.AlteracaoConta
	if err := json.NewDecoder(r.Body).Decode(&alt); err != nil {
		falhar(w, err)
		return
	}
	c, err := s.a.AlterarConta(ctx(r), id, alt)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, ContaParaJSON(c))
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

// ContaJSON é a conta recorrente na API.
type ContaJSON struct {
	ID            int64  `json:"id"`
	Nome          string `json:"nome"`
	ContaHledger  string `json:"conta_hledger"`
	DiaVencimento *int   `json:"dia_vencimento"`
	DiaAlvo       *int   `json:"dia_alvo"`
	Ativa         bool   `json:"ativa"`
	Tags          string `json:"tags"`
	Observacoes   string `json:"observacoes"`
	TetoCentavos  *int64 `json:"teto_centavos"`
	Ordem         int    `json:"ordem"`
	Modelo        string `json:"modelo"`
	Pagador       string `json:"pagador"`
}

// ContaParaJSON converte a conta do banco.
func ContaParaJSON(c banco.Conta) ContaJSON {
	return ContaJSON{c.ID, c.Nome, c.ContaHledger, c.DiaVencimento, c.DiaAlvo, c.Ativa, c.Tags, c.Observacoes, c.TetoCentavos, c.Ordem, c.Modelo, c.Pagador}
}

func (s *servidor) criarOcorrencia(w http.ResponseWriter, r *http.Request) {
	var n app.NovaOcorrencia
	if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
		falhar(w, err)
		return
	}
	o, err := s.a.CriarOcorrencia(ctx(r), n)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusCreated, ParaJSON(o))
}

func (s *servidor) apagarOcorrencia(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		err = s.a.ApagarOcorrencia(ctx(r), id)
	}
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, map[string]bool{"apagada": true})
}

func (s *servidor) criarConta(w http.ResponseWriter, r *http.Request) {
	var alt app.AlteracaoConta
	if err := json.NewDecoder(r.Body).Decode(&alt); err != nil {
		falhar(w, err)
		return
	}
	c, err := s.a.CriarConta(ctx(r), alt)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusCreated, ContaParaJSON(c))
}

func (s *servidor) restaurarVersao(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		falhar(w, err)
		return
	}
	it, err := s.a.RestaurarVersao(ctx(r), id)
	if err != nil {
		falhar(w, err)
		return
	}
	msg := "já estava nessa versão"
	if it != nil {
		msg = it.Alvo + ": " + map[string]string{"alterar": "alterada", "apagar": "apagada", "recriar": "recriada"}[it.Acao]
	}
	responder(w, http.StatusOK, map[string]string{"resultado": msg})
}

// voltarAoPonto: {"evento": id} ou {"quando": RFC 3339}, e "simular".
func (s *servidor) voltarAoPonto(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Evento  *int64 `json:"evento"`
		Quando  string `json:"quando"`
		Simular bool   `json:"simular"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		falhar(w, err)
		return
	}
	var id int64
	switch {
	case in.Evento != nil:
		id = *in.Evento
	case in.Quando != "":
		t, err := time.Parse(time.RFC3339, in.Quando)
		if err != nil {
			falhar(w, fmt.Errorf("quando: use RFC 3339"))
			return
		}
		if id, err = s.a.EventoAte(t); err != nil {
			falhar(w, err)
			return
		}
	default:
		falhar(w, fmt.Errorf("informe evento ou quando"))
		return
	}
	p, err := s.a.VoltarAoPonto(ctx(r), id, in.Simular)
	if err != nil {
		responder(w, http.StatusConflict, map[string]any{"erro": err.Error(), "plano": p})
		return
	}
	responder(w, http.StatusOK, p)
}

// contasHledger lista as contas do hledger e as das contas recorrentes, para sugerir ao digitar.
func (s *servidor) contasHledger(w http.ResponseWriter, r *http.Request) {
	vistas := map[string]bool{}
	out := []string{}
	if saida, err := s.a.Hledger.Rodar(r.Context(), "accounts", nil); err == nil {
		for _, l := range strings.Split(saida, "\n") {
			if l = strings.TrimSpace(l); l != "" && !vistas[l] {
				vistas[l] = true
				out = append(out, l)
			}
		}
	}
	if l, err := s.a.Banco.Contas(); err == nil {
		for _, c := range l {
			if c.ContaHledger != "" && !vistas[c.ContaHledger] {
				vistas[c.ContaHledger] = true
				out = append(out, c.ContaHledger)
			}
		}
	}
	sort.Strings(out)
	responder(w, http.StatusOK, out)
}

func (s *servidor) regras(w http.ResponseWriter, r *http.Request) {
	l, err := s.a.RegrasDeExtrato()
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, l)
}

// importarExtrato recebe o arquivo do extrato (multipart: conta, simular, arquivo) e roda o hledger import.
func (s *servidor) importarExtrato(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		falhar(w, err)
		return
	}
	arq, cab, err := r.FormFile("arquivo")
	if err != nil {
		falhar(w, errors.New("envie o arquivo do extrato"))
		return
	}
	defer arq.Close()
	nome := filepath.Base(cab.Filename)
	if nome == "." || nome == "/" || strings.HasPrefix(nome, ".") {
		falhar(w, errors.New("nome de arquivo inválido"))
		return
	}
	dir, err := os.MkdirTemp("", "bux-extrato-")
	if err != nil {
		falhar(w, err)
		return
	}
	defer os.RemoveAll(dir)
	caminho := filepath.Join(dir, nome)
	f, err := os.Create(caminho)
	if err == nil {
		_, err = io.Copy(f, arq)
		f.Close()
	}
	if err != nil {
		falhar(w, err)
		return
	}
	res, err := s.a.ImportarExtrato(ctx(r), r.FormValue("conta"), caminho, r.FormValue("simular") == "true")
	if err != nil {
		responder(w, http.StatusBadRequest, map[string]string{"erro": err.Error(), "saida": res.Saida})
		return
	}
	responder(w, http.StatusOK, res)
}

func (s *servidor) meses(w http.ResponseWriter, r *http.Request) {
	l, err := s.a.Banco.Meses(r.URL.Query().Get("de"), r.URL.Query().Get("ate"))
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, l)
}

// eu diz quem está usando: o e-mail do login, ou vazio no endereço sem login.
func (s *servidor) eu(w http.ResponseWriter, r *http.Request) {
	responder(w, http.StatusOK, map[string]string{"email": r.Header.Get("X-Bux-Email")})
}

func (s *servidor) lancarTransacao(w http.ResponseWriter, r *http.Request) {
	var t app.Transacao
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		falhar(w, err)
		return
	}
	txt, err := s.a.LancarTransacao(ctx(r), t)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusCreated, map[string]string{"texto": txt})
}

func (s *servidor) baixa(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AntesDe string `json:"antes_de"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		falhar(w, err)
		return
	}
	txt, err := s.a.BaixarAConciliar(ctx(r), in.AntesDe)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusCreated, map[string]string{"texto": txt})
}

func (s *servidor) apagarConta(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		falhar(w, err)
		return
	}
	if err := s.a.ApagarConta(ctx(r), id); err != nil {
		falhar(w, err)
		return
	}
	responder(w, http.StatusOK, map[string]bool{"apagada": true})
}

func (s *servidor) anexos(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		falhar(w, err)
		return
	}
	l, err := s.a.Anexos(id)
	if err != nil {
		falhar(w, err)
		return
	}
	if l == nil {
		l = []string{}
	}
	responder(w, http.StatusOK, l)
}

// anexar recebe multipart com o campo "arquivo" (boleto, fatura, comprovante).
func (s *servidor) anexar(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		falhar(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 21<<20)
	if err := r.ParseMultipartForm(21 << 20); err != nil {
		falhar(w, err)
		return
	}
	arq, cab, err := r.FormFile("arquivo")
	if err != nil {
		falhar(w, errors.New("envie o arquivo"))
		return
	}
	defer arq.Close()
	if err := s.a.Anexar(ctx(r), id, filepath.Base(cab.Filename), arq); err != nil {
		falhar(w, err)
		return
	}
	l, _ := s.a.Anexos(id)
	responder(w, http.StatusCreated, l)
}

func (s *servidor) baixarAnexo(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		falhar(w, err)
		return
	}
	p, err := s.a.CaminhoAnexo(id, r.PathValue("nome"))
	if err != nil {
		responder(w, http.StatusNotFound, map[string]string{"erro": err.Error()})
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeFile(w, r, p)
}

func (s *servidor) removerAnexo(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		falhar(w, err)
		return
	}
	if err := s.a.RemoverAnexo(ctx(r), id, r.PathValue("nome")); err != nil {
		falhar(w, err)
		return
	}
	l, _ := s.a.Anexos(id)
	if l == nil {
		l = []string{}
	}
	responder(w, http.StatusOK, l)
}
