package ferramentas

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rpagliuca/bux/internal/app"
	"github.com/rpagliuca/bux/internal/banco"
)

func sessao(t *testing.T, f *Ferramentas) *mcp.ClientSession {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	if _, err := f.Servidor().Connect(context.Background(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "teste"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// chamar devolve o resultado estruturado em out, ou o texto do erro da ferramenta.
func chamar(t *testing.T, cs *mcp.ClientSession, nome string, args map[string]any, out any) string {
	t.Helper()
	r, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if r.IsError {
		return r.Content[0].(*mcp.TextContent).Text
	}
	b, _ := json.Marshal(r.StructuredContent)
	if err := json.Unmarshal(b, out); err != nil {
		t.Fatal(err)
	}
	return ""
}

func TestAnexosPeloMCP(t *testing.T) {
	a, err := app.Abrir(t.TempDir(), "hledger", false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Fechar()
	c, _ := a.Banco.SalvarConta(banco.Conta{Nome: "Luz", ContaHledger: "despesas:casa:luz", Ativa: true})
	id, _ := a.Banco.SalvarOcorrencia(banco.Ocorrencia{ContaID: c, Competencia: "2027-01", Status: "a_pagar"})

	dir := t.TempDir()
	orig := filepath.Join(dir, "boleto.pdf")
	os.WriteFile(orig, []byte("%PDF-1"), 0o600)

	local := sessao(t, NovoLocal(a))
	remoto := sessao(t, Novo(a))

	var l Anexos
	if e := chamar(t, local, "anexar", map[string]any{"id": id, "caminho": orig}, &l); e != "" {
		t.Fatal(e)
	}
	if len(l.Anexos) != 1 || l.Anexos[0].Nome != "boleto.pdf" || l.Anexos[0].Tamanho != 6 {
		t.Fatalf("anexos %+v", l)
	}
	if e := chamar(t, remoto, "anexar", map[string]any{"id": id, "caminho": orig}, &l); !strings.Contains(e, "só no MCP local") {
		t.Fatalf("remoto leu caminho do disco: %q", e)
	}
	b64 := base64.StdEncoding.EncodeToString([]byte("%PDF-2"))
	if e := chamar(t, remoto, "anexar", map[string]any{"id": id, "nome": "comprovante.pdf", "conteudo_base64": b64}, &l); e != "" {
		t.Fatal(e)
	}
	if e := chamar(t, remoto, "listar_anexos", map[string]any{"id": id}, &l); e != "" || len(l.Anexos) != 2 {
		t.Fatalf("lista %+v %q", l, e)
	}

	var bx AnexoBaixado
	if e := chamar(t, remoto, "baixar_anexo", map[string]any{"id": id, "nome": "boleto.pdf"}, &bx); e != "" || bx.Caminho != "" || bx.Conteudo != base64.StdEncoding.EncodeToString([]byte("%PDF-1")) {
		t.Fatalf("baixar remoto %+v %q", bx, e)
	}
	copia := filepath.Join(dir, "copia.pdf")
	if e := chamar(t, local, "baixar_anexo", map[string]any{"id": id, "nome": "comprovante.pdf", "salvar_em": copia}, &bx); e != "" || bx.Caminho == "" {
		t.Fatalf("baixar local %+v %q", bx, e)
	}
	if b, _ := os.ReadFile(copia); string(b) != "%PDF-2" {
		t.Fatalf("cópia %q", b)
	}
	if e := chamar(t, local, "baixar_anexo", map[string]any{"id": id, "nome": "comprovante.pdf", "salvar_em": copia}, &bx); e == "" {
		t.Fatal("sobrescreveu salvar_em")
	}

	if e := chamar(t, local, "remover_anexo", map[string]any{"id": id, "nome": "boleto.pdf"}, &l); e != "" || len(l.Anexos) != 1 {
		t.Fatalf("remover %+v %q", l, e)
	}
	ev, _ := a.Historico(banco.FiltroHistorico{Ref: fmt.Sprintf("ocorrencia:%d", id), Limite: 10})
	acoes := map[string]int{}
	for _, e := range ev {
		if e.Erro == "" {
			acoes[e.Operacao]++
		}
	}
	if acoes["anexar"] != 2 || acoes["remover_anexo"] != 1 {
		t.Fatalf("histórico %v", acoes)
	}
}
