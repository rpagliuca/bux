// Package banco guarda a agenda de contas a pagar: cada conta recorrente e as
// suas ocorrências mensais, com status. As transações em si ficam no hledger;
// a ocorrência aponta para a transação pela tag bux:<id>.
package banco

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Status de uma ocorrência mensal.
const (
	StatusAPagar          = "a_pagar"           // conta chegou (valor conhecido), ainda não paga
	StatusAFaturar        = "a_faturar"         // conta ainda não chegou: valor estimado
	StatusPago            = "pago"              // paga por mim (gera transação no hledger)
	StatusSemConsumo      = "sem_consumo"       // nada a pagar no mês
	StatusPagoPorTerceiro = "pago_por_terceiro" // outra pessoa pagou (não gera transação)
	StatusCancelado       = "cancelado"         // serviço não existe neste mês
	StatusPrevisao        = "previsao"          // linha de previsão ou estimativa
	StatusDesconhecido    = "desconhecido"      // situação que precisa de revisão
	StatusEmCancelamento  = "em_cancelamento"   // cancelamento pedido; pode vir um residual
	StatusEmContratacao   = "em_contratacao"    // contratado; a cobrança pode começar neste mês
	StatusForaDoControle  = "fora_do_controle"  // neste mês a conta é de outra pessoa e não entra no controle
)

// StatusValidos lista os status aceitos.
var StatusValidos = []string{StatusAFaturar, StatusAPagar, StatusPago, StatusSemConsumo, StatusPagoPorTerceiro, StatusCancelado, StatusPrevisao, StatusDesconhecido, StatusEmCancelamento, StatusEmContratacao, StatusForaDoControle}

const esquema = `
PRAGMA foreign_keys = ON;
CREATE TABLE IF NOT EXISTS contas (
	id             INTEGER PRIMARY KEY,
	nome           TEXT NOT NULL UNIQUE,
	conta_hledger  TEXT NOT NULL DEFAULT '',
	dia_vencimento INTEGER,
	dia_alvo       INTEGER,
	ativa          INTEGER NOT NULL DEFAULT 1,
	ordem          INTEGER NOT NULL DEFAULT 0,
	observacoes    TEXT NOT NULL DEFAULT '',
	tags           TEXT NOT NULL DEFAULT '' -- tags do hledger postas em cada transação, como "imovel:centro"
);
CREATE TABLE IF NOT EXISTS ocorrencias (
	id                 INTEGER PRIMARY KEY,
	conta_id           INTEGER NOT NULL REFERENCES contas(id),
	competencia        TEXT NOT NULL CHECK (competencia GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]'),
	vencimento         TEXT,
	data_alvo          TEXT,
	valor_centavos     INTEGER,
	status             TEXT NOT NULL, -- validado em Go (StatusValidos), para não exigir migração a cada status novo
	pagador            TEXT NOT NULL DEFAULT '',
	contrapartida      TEXT NOT NULL DEFAULT '',
	situacao_original  TEXT NOT NULL DEFAULT '',
	pago_em            TEXT,
	origem             TEXT NOT NULL DEFAULT '',
	observacao         TEXT NOT NULL DEFAULT '',
	UNIQUE (conta_id, competencia)
);
CREATE INDEX IF NOT EXISTS ocorrencias_competencia ON ocorrencias(competencia);
`

// Banco é a conexão com o SQLite do bux.
type Banco struct{ db *sql.DB }

// Abrir abre (e cria, se preciso) o banco no caminho dado.
func Abrir(caminho string) (*Banco, error) {
	db, err := sql.Open("sqlite", "file:"+caminho+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(esquema + esquemaHistorico); err != nil {
		db.Close()
		return nil, fmt.Errorf("criando esquema: %w", err)
	}
	b := &Banco{db: db}
	if err := b.colunaNova("contas", "teto_centavos", "INTEGER"); err != nil {
		db.Close()
		return nil, err
	}
	// estado: a versão completa do objeto depois da operação (para "restaurar esta versão").
	// modelo: como lançar a conta no hledger ao pagar; lancamentos: o lançamento escolhido ao pagar.
	// pagador: quem paga a conta quando não é o dono (os meses novos já nascem com ele).
	if err := b.colunaNova("contas", "pagador", "TEXT NOT NULL DEFAULT ''"); err != nil {
		db.Close()
		return nil, err
	}
	if err := b.colunaNova("contas", "modelo", "TEXT NOT NULL DEFAULT ''"); err != nil {
		db.Close()
		return nil, err
	}
	if err := b.colunaNova("ocorrencias", "lancamentos", "TEXT NOT NULL DEFAULT ''"); err != nil {
		db.Close()
		return nil, err
	}
	if err := b.colunaNova("historico", "estado", "TEXT NOT NULL DEFAULT ''"); err != nil {
		db.Close()
		return nil, err
	}
	// nome_origem: o nome da conta na planilha, para reimportar mesmo depois de renomeada no bux.
	if err := b.colunaNova("contas", "nome_origem", "TEXT NOT NULL DEFAULT ''"); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`UPDATE contas SET nome_origem = nome WHERE nome_origem = '' AND id IN (SELECT conta_id FROM ocorrencias WHERE origem NOT IN ('manual', 'bux'))`); err != nil {
		db.Close()
		return nil, err
	}
	return b, nil
}

// Fechar fecha a conexão.
func (b *Banco) Fechar() error { return b.db.Close() }

// Conta é uma conta recorrente (boleto, fatura, mensalidade).
type Conta struct {
	ID            int64
	Nome          string
	ContaHledger  string
	DiaVencimento *int
	DiaAlvo       *int
	Ativa         bool
	Ordem         int
	Pagador       string // quem paga quando não é o dono; vazio = o dono
	Modelo        string // JSON [{conta, parte}]: parte "100%", "-40%", "R$ 10,00" ou "" (o resto)
	Observacoes   string
	Tags          string
	TetoCentavos  *int64 // teto mensal (orçamento); acima dele a agenda avisa
}

// Ocorrencia é a conta num mês (competência AAAA-MM).
type Ocorrencia struct {
	ID               int64
	ContaID          int64
	ContaNome        string
	ContaHledger     string
	ContaTags        string
	ContaTeto        *int64
	ContaOrdem       int
	ContaModelo      string
	ContaAtiva       bool
	ContaObservacoes string // observações da conta recorrente (instruções de pagamento), iguais em todos os meses
	Lancamentos      string // JSON [{conta, valor_centavos}]; vazio = conta_hledger contra contrapartida
	Competencia      string
	Vencimento       *time.Time
	DataAlvo         *time.Time
	ValorCentavos    *int64
	Status           string
	Pagador          string
	Contrapartida    string
	SituacaoOriginal string
	PagoEm           *time.Time
	Origem           string
	Observacao       string
}

// SalvarConta é usada pela importação: atualiza a conta que veio com esse nome da
// origem (mesmo que já tenha sido renomeada no bux, o nome atual é mantido), ou a de
// mesmo nome, ou cria uma nova. Devolve o id.
func (b *Banco) SalvarConta(c Conta) (int64, error) {
	var id int64
	err := b.db.QueryRow(`SELECT id FROM contas WHERE nome_origem = ? UNION ALL SELECT id FROM contas WHERE nome = ? LIMIT 1`, c.Nome, c.Nome).Scan(&id)
	switch {
	case err == sql.ErrNoRows:
		err = b.db.QueryRow(`
			INSERT INTO contas (nome, conta_hledger, dia_vencimento, dia_alvo, ativa, ordem, observacoes, tags, nome_origem)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			c.Nome, c.ContaHledger, c.DiaVencimento, c.DiaAlvo, c.Ativa, c.Ordem, c.Observacoes, c.Tags, c.Nome).Scan(&id)
		return id, err
	case err != nil:
		return 0, err
	}
	_, err = b.db.Exec(`UPDATE contas SET conta_hledger=?, dia_vencimento=?, dia_alvo=?, ativa=?, ordem=?, observacoes=?, tags=?, nome_origem=? WHERE id=?`,
		c.ContaHledger, c.DiaVencimento, c.DiaAlvo, c.Ativa, c.Ordem, c.Observacoes, c.Tags, c.Nome, id)
	return id, err
}

const dataISO = "2006-01-02"

func dataOuNulo(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format(dataISO)
}

// SalvarOcorrencia cria ou substitui a ocorrência da conta na competência.
func (b *Banco) SalvarOcorrencia(o Ocorrencia) (int64, error) {
	if !statusValido(o.Status) {
		return 0, fmt.Errorf("status inválido: %q", o.Status)
	}
	// Id novo nunca reaproveita o de uma ocorrência apagada: o histórico aponta para ele.
	// Na atualização (mesma conta e competência), o id existente fica.
	id := o.ID
	if id == 0 {
		var err error
		if id, err = b.proximoID("ocorrencias", "ocorrencia:"); err != nil {
			return 0, err
		}
	}
	err := b.db.QueryRow(`
		INSERT INTO ocorrencias (id, conta_id, competencia, vencimento, data_alvo, valor_centavos, status,
			pagador, contrapartida, situacao_original, pago_em, origem, observacao, lancamentos)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(conta_id, competencia) DO UPDATE SET vencimento=excluded.vencimento,
			data_alvo=excluded.data_alvo, valor_centavos=excluded.valor_centavos, status=excluded.status,
			pagador=excluded.pagador, contrapartida=excluded.contrapartida,
			situacao_original=excluded.situacao_original, pago_em=excluded.pago_em, origem=excluded.origem,
			observacao=excluded.observacao, lancamentos=excluded.lancamentos
		RETURNING id`,
		id, o.ContaID, o.Competencia, dataOuNulo(o.Vencimento), dataOuNulo(o.DataAlvo), o.ValorCentavos,
		o.Status, o.Pagador, o.Contrapartida, o.SituacaoOriginal, dataOuNulo(o.PagoEm), o.Origem, o.Observacao, o.Lancamentos).Scan(&id)
	return id, err
}

func statusValido(s string) bool {
	for _, v := range StatusValidos {
		if v == s {
			return true
		}
	}
	return false
}

// Filtro restringe a listagem de ocorrências. Campos vazios não filtram.
type Filtro struct {
	ID      int64
	De, Ate string // competências AAAA-MM, inclusivas
	Status  []string
	Conta   string // trecho do nome
}

// Ocorrencias lista ocorrências em ordem de competência e de conta.
func (b *Banco) Ocorrencias(f Filtro) ([]Ocorrencia, error) {
	q := `SELECT o.id, o.conta_id, c.nome, c.conta_hledger, c.tags, c.teto_centavos, c.ordem, c.modelo, c.ativa, c.observacoes, o.competencia, o.vencimento, o.data_alvo,
			o.valor_centavos, o.status, o.pagador, o.contrapartida, o.situacao_original, o.pago_em, o.origem, o.observacao, o.lancamentos
		FROM ocorrencias o JOIN contas c ON c.id = o.conta_id WHERE 1=1`
	var args []any
	if f.ID != 0 {
		q += " AND o.id = ?"
		args = append(args, f.ID)
	}
	if f.De != "" {
		q += " AND o.competencia >= ?"
		args = append(args, f.De)
	}
	if f.Ate != "" {
		q += " AND o.competencia <= ?"
		args = append(args, f.Ate)
	}
	if f.Conta != "" {
		q += " AND c.nome LIKE ?"
		args = append(args, "%"+f.Conta+"%")
	}
	if len(f.Status) > 0 {
		q += " AND o.status IN (?" + repetir(",?", len(f.Status)-1) + ")"
		for _, s := range f.Status {
			args = append(args, s)
		}
	}
	q += " ORDER BY o.competencia, c.ordem, c.nome"
	rows, err := b.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ocorrencia
	for rows.Next() {
		var o Ocorrencia
		var venc, alvo, pago sql.NullString
		var valor sql.NullInt64
		if err := rows.Scan(&o.ID, &o.ContaID, &o.ContaNome, &o.ContaHledger, &o.ContaTags, &o.ContaTeto, &o.ContaOrdem, &o.ContaModelo, &o.ContaAtiva, &o.ContaObservacoes, &o.Competencia, &venc, &alvo,
			&valor, &o.Status, &o.Pagador, &o.Contrapartida, &o.SituacaoOriginal, &pago, &o.Origem, &o.Observacao, &o.Lancamentos); err != nil {
			return nil, err
		}
		o.Vencimento, o.DataAlvo, o.PagoEm = lerData(venc), lerData(alvo), lerData(pago)
		if valor.Valid {
			v := valor.Int64
			o.ValorCentavos = &v
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Contas lista as contas em ordem.
func (b *Banco) Contas() ([]Conta, error) {
	rows, err := b.db.Query(`SELECT id, nome, conta_hledger, dia_vencimento, dia_alvo, ativa, ordem, observacoes, tags, teto_centavos, modelo, pagador
		FROM contas ORDER BY ordem, nome`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Conta
	for rows.Next() {
		var c Conta
		var venc, alvo sql.NullInt64
		if err := rows.Scan(&c.ID, &c.Nome, &c.ContaHledger, &venc, &alvo, &c.Ativa, &c.Ordem, &c.Observacoes, &c.Tags, &c.TetoCentavos, &c.Modelo, &c.Pagador); err != nil {
			return nil, err
		}
		if venc.Valid {
			v := int(venc.Int64)
			c.DiaVencimento = &v
		}
		if alvo.Valid {
			v := int(alvo.Int64)
			c.DiaAlvo = &v
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ApagarOrigem remove as ocorrências de uma origem (para reimportar do zero).
func (b *Banco) ApagarOrigem(origem string) (int64, error) {
	if origem == "" {
		return 0, errors.New("origem vazia")
	}
	r, err := b.db.Exec(`DELETE FROM ocorrencias WHERE origem = ?`, origem)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func lerData(s sql.NullString) *time.Time {
	if !s.Valid {
		return nil
	}
	t, err := time.Parse(dataISO, s.String)
	if err != nil {
		return nil
	}
	return &t
}

func repetir(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

// Obter devolve uma ocorrência pelo id.
func (b *Banco) Obter(id int64) (Ocorrencia, error) {
	l, err := b.Ocorrencias(Filtro{ID: id})
	if err != nil {
		return Ocorrencia{}, err
	}
	if len(l) == 0 {
		return Ocorrencia{}, ErrNaoEncontrada
	}
	return l[0], nil
}

// ErrNaoEncontrada indica id inexistente.
var ErrNaoEncontrada = errors.New("não encontrada")

// StatusValido diz se o status é aceito.
func StatusValido(s string) bool { return statusValido(s) }

// AtivarConta liga ou desliga uma conta.
func (b *Banco) AtivarConta(id int64, ativa bool) error {
	r, err := b.db.Exec(`UPDATE contas SET ativa = ? WHERE id = ?`, ativa, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNaoEncontrada
	}
	return nil
}

// ApagarGeradas remove as ocorrências da competência criadas pela geração do
// mês (origem "bux") que ainda não foram pagas.
func (b *Banco) ApagarGeradas(competencia string) (int64, error) {
	r, err := b.db.Exec(`DELETE FROM ocorrencias WHERE origem = 'bux' AND competencia = ? AND status != ?`, competencia, StatusPago)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

const esquemaHistorico = `
CREATE TABLE IF NOT EXISTS historico (
	id        INTEGER PRIMARY KEY,
	quando    TEXT NOT NULL,             -- RFC 3339, UTC
	autor     TEXT NOT NULL DEFAULT '',  -- e-mail do login, ou "local", "sistema"
	origem    TEXT NOT NULL DEFAULT '',  -- web, mcp, cli, sistema
	operacao  TEXT NOT NULL,
	alvo      TEXT NOT NULL DEFAULT '',  -- o que mudou, legível (conta e competência)
	ref       TEXT NOT NULL DEFAULT '',  -- id do que mudou, como "ocorrencia:123"
	mudancas  TEXT NOT NULL DEFAULT '',  -- JSON {campo: [antes, depois]}
	detalhe   TEXT NOT NULL DEFAULT '',
	erro      TEXT NOT NULL DEFAULT ''   -- preenchido quando a operação falhou
);
CREATE INDEX IF NOT EXISTS historico_quando ON historico(quando);
CREATE INDEX IF NOT EXISTS historico_ref ON historico(ref);
`

// Evento é uma linha do histórico de alterações.
type Evento struct {
	ID       int64     `json:"id"`
	Quando   time.Time `json:"quando"`
	Autor    string    `json:"autor"`
	Origem   string    `json:"origem"`
	Operacao string    `json:"operacao"`
	Alvo     string    `json:"alvo"`
	Ref      string    `json:"ref"`
	Mudancas string    `json:"mudancas"`
	Detalhe  string    `json:"detalhe"`
	Erro     string    `json:"erro"`
	Estado   string    `json:"estado,omitempty"` // fotos dos objetos antes e depois (JSON)
	Objetos  int       `json:"objetos"`          // quantos objetos a operação tocou (calculado)
}

// Registrar grava um evento no histórico.
func (b *Banco) Registrar(e Evento) error {
	_, err := b.db.Exec(`INSERT INTO historico (quando, autor, origem, operacao, alvo, ref, mudancas, detalhe, erro, estado) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		e.Quando.UTC().Format(time.RFC3339Nano), e.Autor, e.Origem, e.Operacao, e.Alvo, e.Ref, e.Mudancas, e.Detalhe, e.Erro, e.Estado)
	return err
}

// FiltroHistorico restringe a consulta ao histórico.
type FiltroHistorico struct {
	Ref    string // "ocorrencia:123"
	Limite int    // padrão 200
	Antes  int64  // paginação: só ids menores
	Depois int64  // só ids maiores, em ordem crescente (sem limite)
}

// Historico devolve os eventos mais recentes primeiro.
func (b *Banco) Historico(f FiltroHistorico) ([]Evento, error) {
	q := `SELECT id, quando, autor, origem, operacao, alvo, ref, mudancas, detalhe, erro, estado FROM historico WHERE 1=1`
	var args []any
	if f.Ref != "" {
		q += " AND ref = ?"
		args = append(args, f.Ref)
	}
	if f.Antes > 0 {
		q += " AND id < ?"
		args = append(args, f.Antes)
	}
	if f.Depois > 0 || (f.Depois == 0 && f.Limite < 0) {
		q += " AND id > ? ORDER BY id"
		args = append(args, f.Depois)
	} else {
		if f.Limite <= 0 {
			f.Limite = 200
		}
		q += " ORDER BY id DESC LIMIT ?"
		args = append(args, f.Limite)
	}
	rows, err := b.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Evento{}
	for rows.Next() {
		var e Evento
		var quando string
		if err := rows.Scan(&e.ID, &quando, &e.Autor, &e.Origem, &e.Operacao, &e.Alvo, &e.Ref, &e.Mudancas, &e.Detalhe, &e.Erro, &e.Estado); err != nil {
			return nil, err
		}
		e.Quando, _ = time.Parse(time.RFC3339Nano, quando)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ObterConta devolve uma conta pelo id.
func (b *Banco) ObterConta(id int64) (Conta, error) {
	l, err := b.Contas()
	if err != nil {
		return Conta{}, err
	}
	for _, c := range l {
		if c.ID == id {
			return c, nil
		}
	}
	return Conta{}, ErrNaoEncontrada
}

// CriarConta insere uma conta nova; recusa nome repetido.
func (b *Banco) CriarConta(c Conta) (int64, error) {
	// Com c.ID preenchido (restauração), recria com o mesmo id se estiver livre.
	id := c.ID
	var err error
	if id > 0 {
		var n int
		if err = b.db.QueryRow(`SELECT count(*) FROM contas WHERE id = ?`, id).Scan(&n); err != nil {
			return 0, err
		}
		if n > 0 {
			id = 0
		}
	}
	if id == 0 {
		if id, err = b.proximoID("contas", "conta:"); err != nil {
			return 0, err
		}
	}
	err = b.db.QueryRow(`INSERT INTO contas (id, nome, conta_hledger, dia_vencimento, dia_alvo, ativa, ordem, observacoes, tags, teto_centavos, modelo, pagador)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		id, c.Nome, c.ContaHledger, c.DiaVencimento, c.DiaAlvo, c.Ativa, c.Ordem, c.Observacoes, c.Tags, c.TetoCentavos, c.Modelo, c.Pagador).Scan(&id)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return 0, fmt.Errorf("já existe uma conta chamada %q", c.Nome)
	}
	return id, err
}

// AtualizarConta grava todos os campos da conta de mesmo id.
func (b *Banco) AtualizarConta(c Conta) error {
	r, err := b.db.Exec(`UPDATE contas SET nome=?, conta_hledger=?, dia_vencimento=?, dia_alvo=?, ativa=?, ordem=?, observacoes=?, tags=?, teto_centavos=?, modelo=?, pagador=? WHERE id=?`,
		c.Nome, c.ContaHledger, c.DiaVencimento, c.DiaAlvo, c.Ativa, c.Ordem, c.Observacoes, c.Tags, c.TetoCentavos, c.Modelo, c.Pagador, c.ID)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return fmt.Errorf("já existe uma conta chamada %q", c.Nome)
		}
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNaoEncontrada
	}
	return nil
}

// ApagarOcorrencia remove uma ocorrência.
func (b *Banco) ApagarOcorrencia(id int64) error {
	r, err := b.db.Exec(`DELETE FROM ocorrencias WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNaoEncontrada
	}
	return nil
}

// ExisteOcorrencia diz se a conta já tem ocorrência na competência.
func (b *Banco) ExisteOcorrencia(contaID int64, competencia string) (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT count(*) FROM ocorrencias WHERE conta_id = ? AND competencia = ?`, contaID, competencia).Scan(&n)
	return n > 0, err
}

// ApagarOrigemExceto remove as ocorrências da origem cujo id não está na lista.
func (b *Banco) ApagarOrigemExceto(origem string, manter []int64) (int64, error) {
	if origem == "" {
		return 0, errors.New("origem vazia")
	}
	j, _ := json.Marshal(manter)
	if manter == nil {
		j = []byte("[]")
	}
	r, err := b.db.Exec(`DELETE FROM ocorrencias WHERE origem = ? AND id NOT IN (SELECT value FROM json_each(?))`, origem, string(j))
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// Mes resume a agenda de uma competência.
type Mes struct {
	Competencia string `json:"competencia"`
	Contas      int    `json:"contas"`
	Previsto    int64  `json:"previsto"` // tudo que você paga: a pagar + pago + previsões e afins
	Pago        int64  `json:"pago"`
	APagar      int64  `json:"a_pagar"`   // a pagar + a faturar
	Terceiros   int64  `json:"terceiros"` // pago por terceiro
	NAPagar     int    `json:"n_a_pagar"`
}

// Meses resume a agenda por competência no intervalo (AAAA-MM, inclusive; vazio não limita).
func (b *Banco) Meses(de, ate string) ([]Mes, error) {
	rows, err := b.db.Query(`
		SELECT competencia, count(*),
			sum(CASE WHEN status NOT IN ('pago_por_terceiro','cancelado','sem_consumo','fora_do_controle') THEN ifnull(valor_centavos,0) ELSE 0 END),
			sum(CASE WHEN status = 'pago' THEN ifnull(valor_centavos,0) ELSE 0 END),
			sum(CASE WHEN status IN ('a_pagar','a_faturar') THEN ifnull(valor_centavos,0) ELSE 0 END),
			sum(CASE WHEN status = 'pago_por_terceiro' THEN ifnull(valor_centavos,0) ELSE 0 END),
			sum(CASE WHEN status IN ('a_pagar','a_faturar') THEN 1 ELSE 0 END)
		FROM ocorrencias WHERE (? = '' OR competencia >= ?) AND (? = '' OR competencia <= ?)
		GROUP BY competencia ORDER BY competencia`, de, de, ate, ate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Mes{}
	for rows.Next() {
		var m Mes
		if err := rows.Scan(&m.Competencia, &m.Contas, &m.Previsto, &m.Pago, &m.APagar, &m.Terceiros, &m.NAPagar); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// colunaNova acrescenta a coluna se ela ainda não existe (migração de bancos antigos).
func (b *Banco) colunaNova(tabela, coluna, tipo string) error {
	var n int
	if err := b.db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, tabela, coluna).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := b.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", tabela, coluna, tipo))
	return err
}

// ApagarConta remove uma conta sem lançamentos.
func (b *Banco) ApagarConta(id int64) error {
	var n int
	if err := b.db.QueryRow(`SELECT count(*) FROM ocorrencias WHERE conta_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("a conta tem %d lançamento(s); apague-os antes ou desative a conta", n)
	}
	r, err := b.db.Exec(`DELETE FROM contas WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNaoEncontrada
	}
	return nil
}

// DB expõe a conexão (testes).
func (b *Banco) DB() *sql.DB { return b.db }

// proximoID é maior que qualquer id da tabela e que qualquer id citado no histórico
// (ref "prefixo<id>"), para um objeto novo nunca herdar o histórico de um apagado.
func (b *Banco) proximoID(tabela, prefixo string) (int64, error) {
	var n int64
	err := b.db.QueryRow(fmt.Sprintf(`SELECT max(ifnull((SELECT max(id) FROM %s), 0),
		ifnull((SELECT max(CAST(substr(ref, %d) AS INTEGER)) FROM historico WHERE ref LIKE ?), 0)) + 1`, tabela, len(prefixo)+1),
		prefixo+"%").Scan(&n)
	return n, err
}

// IDLivre diz se o id não está em uso na tabela de ocorrências.
func (b *Banco) IDLivre(id int64) (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT count(*) FROM ocorrencias WHERE id = ?`, id).Scan(&n)
	return n == 0, err
}
