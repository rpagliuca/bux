package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rpagliuca/bux/internal/journal"
)

// Posting é uma linha (posting) de uma transação; sem valor, o hledger completa.
type Posting struct {
	Conta         string `json:"conta"`
	ValorCentavos *int64 `json:"valor_centavos,omitempty"`
}

// Transacao é uma transação livre do hledger (transferência, ativo, ajuste, saldo inicial).
type Transacao struct {
	Data        string    `json:"data"` // AAAA-MM-DD
	Descricao   string    `json:"descricao"`
	Lancamentos []Posting `json:"lancamentos"`
	Comentario  string    `json:"comentario,omitempty"`
}

// ArquivoManual é onde as transações livres são gravadas.
const ArquivoManual = "manual.journal"

// texto monta a transação no formato do journal.
func (t Transacao) texto() (string, error) {
	if _, err := time.Parse("2006-01-02", t.Data); err != nil {
		return "", errors.New("data: use AAAA-MM-DD")
	}
	desc := strings.TrimSpace(strings.ReplaceAll(t.Descricao, "\n", " "))
	if desc == "" {
		return "", errors.New("informe a descrição")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s * %s", t.Data, desc)
	if c := strings.TrimSpace(strings.ReplaceAll(t.Comentario, "\n", " ")); c != "" {
		fmt.Fprintf(&b, "  ; %s", c)
	}
	b.WriteString("\n")
	semValor, soma, n := 0, int64(0), 0
	for _, l := range t.Lancamentos {
		conta := strings.TrimSpace(l.Conta)
		if conta == "" {
			continue
		}
		if strings.ContainsAny(conta, "\n;") || strings.Contains(conta, "  ") {
			return "", fmt.Errorf("conta inválida %q", conta)
		}
		n++
		if l.ValorCentavos == nil {
			semValor++
			fmt.Fprintf(&b, "    %s\n", conta)
			continue
		}
		soma += *l.ValorCentavos
		fmt.Fprintf(&b, "    %-40s  %s\n", conta, journal.FormatarValor(*l.ValorCentavos))
	}
	switch {
	case n < 2:
		return "", errors.New("uma transação precisa de pelo menos duas contas")
	case semValor > 1:
		return "", errors.New("só uma conta pode ficar sem valor")
	case semValor == 0 && soma != 0:
		return "", fmt.Errorf("a soma dos valores precisa dar zero (deu %s); ou deixe uma conta sem valor", journal.FormatarValor(soma))
	}
	return b.String(), nil
}

// LancarTransacao acrescenta a transação ao manual.journal, confere com hledger check
// (desfaz se falhar), faz commit e registra no histórico.
func (a *App) LancarTransacao(ctx context.Context, t Transacao) (txt string, err error) {
	if txt, err = t.texto(); err != nil {
		a.Registrar(ctx, "lancar_transacao", t.Descricao, "", nil, txt, err)
		return txt, err
	}
	b := make([]byte, 6)
	rand.Read(b)
	return txt, a.gravarTransacao(ctx, "transacao:"+hex.EncodeToString(b), t.Descricao, txt)
}

// Cabeçalho do manual.journal quando ele ainda não existe.
const cabecalhoManual = "decimal-mark ,\n; Lançamentos à mão: saldos iniciais, ativos, ajustes.\n"

// gravarTransacao acrescenta o texto ao manual.journal (se ainda não estiver lá).
func (a *App) gravarTransacao(ctx context.Context, ref, descricao, txt string) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		a.RegistrarVersao(ctx, "lancar_transacao", descricao, ref, nil, txt, so(ref, nil), so(ref, map[string]string{"texto": txt}), err)
	}()
	arq := filepath.Join(a.Dados, ArquivoManual)
	antes, err := os.ReadFile(arq)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if strings.Contains(string(antes), txt) {
		return nil
	}
	if len(antes) == 0 {
		antes = []byte(cabecalhoManual)
	}
	if err = os.WriteFile(arq, append(append([]byte{}, antes...), txt...), 0o644); err != nil {
		return err
	}
	if saida, e := a.Hledger.Rodar(ctx, "check", nil); e != nil {
		os.WriteFile(arq, antes, 0o644)
		return fmt.Errorf("o hledger recusou a transação (nada foi gravado): %v %s", e, saida)
	}
	return a.commit("transação " + descricao)
}

// removerTransacao tira o texto do manual.journal (se estiver lá).
func (a *App) removerTransacao(ctx context.Context, ref, descricao, txt string) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		a.RegistrarVersao(ctx, "remover_transacao", descricao, ref, nil, txt, so(ref, map[string]string{"texto": txt}), so(ref, nil), err)
	}()
	arq := filepath.Join(a.Dados, ArquivoManual)
	antes, err := os.ReadFile(arq)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if !strings.Contains(string(antes), txt) {
		return nil
	}
	if err = os.WriteFile(arq, []byte(strings.Replace(string(antes), txt, "", 1)), 0o644); err != nil {
		return err
	}
	if saida, e := a.Hledger.Rodar(ctx, "check", nil); e != nil {
		os.WriteFile(arq, antes, 0o644)
		return fmt.Errorf("o hledger recusou o journal sem a transação (nada mudou): %v %s", e, saida)
	}
	return a.commit("transação removida: " + descricao)
}
