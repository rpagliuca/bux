package ferramentas

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// AnexoMCP é um arquivo anexado a uma ocorrência.
type AnexoMCP struct {
	Nome    string `json:"nome"`
	Tamanho int64  `json:"tamanho_bytes"`
}

// Anexos é a lista de anexos de uma ocorrência.
type Anexos struct {
	Ocorrencia int64      `json:"ocorrencia"`
	Anexos     []AnexoMCP `json:"anexos"`
}

func (f *Ferramentas) lista(id int64) (Anexos, error) {
	out := Anexos{Ocorrencia: id, Anexos: []AnexoMCP{}}
	nomes, err := f.a.Anexos(id)
	for _, n := range nomes {
		an := AnexoMCP{Nome: n}
		if p, e := f.a.CaminhoAnexo(id, n); e == nil {
			if st, e := os.Stat(p); e == nil {
				an.Tamanho = st.Size()
			}
		}
		out.Anexos = append(out.Anexos, an)
	}
	return out, err
}

func (f *Ferramentas) listarAnexos(_ context.Context, _ *mcp.CallToolRequest, in ID) (*mcp.CallToolResult, Anexos, error) {
	if _, err := f.a.Banco.Obter(in.ID); err != nil {
		return nil, Anexos{}, err
	}
	l, err := f.lista(in.ID)
	return nil, l, err
}

// NovoAnexo é o pedido de anexar.
type NovoAnexo struct {
	ID       int64  `json:"id" jsonschema:"id da ocorrência (agenda)"`
	Nome     string `json:"nome,omitempty" jsonschema:"nome do arquivo no bux, como boleto-2027-01.pdf; padrão: o nome do caminho"`
	Caminho  string `json:"caminho,omitempty" jsonschema:"caminho absoluto do arquivo no disco (só no MCP local)"`
	Conteudo string `json:"conteudo_base64,omitempty" jsonschema:"conteúdo do arquivo em base64, no lugar do caminho"`
}

func (f *Ferramentas) anexar(ctx context.Context, req *mcp.CallToolRequest, in NovoAnexo) (*mcp.CallToolResult, Anexos, error) {
	nome := strings.TrimSpace(in.Nome)
	var r io.Reader
	switch {
	case in.Caminho != "" && in.Conteudo != "":
		return nil, Anexos{}, errors.New("mande caminho ou conteudo_base64, não os dois")
	case in.Caminho != "":
		if !f.local {
			return nil, Anexos{}, errors.New("caminho só no MCP local; no conector remoto mande conteudo_base64")
		}
		if !filepath.IsAbs(in.Caminho) {
			return nil, Anexos{}, fmt.Errorf("caminho %q não é absoluto", in.Caminho)
		}
		st, err := os.Stat(in.Caminho)
		if err != nil {
			return nil, Anexos{}, err
		}
		if !st.Mode().IsRegular() {
			return nil, Anexos{}, fmt.Errorf("%q não é um arquivo", in.Caminho)
		}
		arq, err := os.Open(in.Caminho)
		if err != nil {
			return nil, Anexos{}, err
		}
		defer arq.Close()
		r = arq
		if nome == "" {
			nome = filepath.Base(in.Caminho)
		}
	case in.Conteudo != "":
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(in.Conteudo), ""))
		if err != nil {
			return nil, Anexos{}, fmt.Errorf("conteudo_base64 inválido: %w", err)
		}
		if nome == "" {
			return nil, Anexos{}, errors.New("com conteudo_base64, informe o nome do arquivo")
		}
		r = bytes.NewReader(b)
	default:
		return nil, Anexos{}, errors.New("mande caminho ou conteudo_base64")
	}
	if err := f.a.Anexar(autor(ctx, req), in.ID, nome, r); err != nil {
		return nil, Anexos{}, err
	}
	l, err := f.lista(in.ID)
	return nil, l, err
}

// PedidoAnexo identifica um anexo.
type PedidoAnexo struct {
	ID   int64  `json:"id" jsonschema:"id da ocorrência (agenda)"`
	Nome string `json:"nome" jsonschema:"nome do arquivo, como listar_anexos mostra"`
}

// PedidoBaixar é o pedido de baixar um anexo.
type PedidoBaixar struct {
	PedidoAnexo
	SalvarEm string `json:"salvar_em,omitempty" jsonschema:"só no MCP local: caminho absoluto para copiar o arquivo (não sobrescreve)"`
	Conteudo bool   `json:"conteudo,omitempty" jsonschema:"só no MCP local: traz também o conteúdo em base64 (no remoto vem sempre)"`
}

// AnexoBaixado é o anexo devolvido.
type AnexoBaixado struct {
	Nome     string `json:"nome"`
	Tamanho  int64  `json:"tamanho_bytes"`
	Caminho  string `json:"caminho,omitempty"`
	SalvoEm  string `json:"salvo_em,omitempty"`
	Conteudo string `json:"conteudo_base64,omitempty"`
}

func (f *Ferramentas) baixarAnexo(_ context.Context, _ *mcp.CallToolRequest, in PedidoBaixar) (*mcp.CallToolResult, AnexoBaixado, error) {
	p, err := f.a.CaminhoAnexo(in.ID, in.Nome)
	if err != nil {
		return nil, AnexoBaixado{}, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, AnexoBaixado{}, err
	}
	out := AnexoBaixado{Nome: filepath.Base(p), Tamanho: int64(len(b))}
	if !f.local {
		if in.SalvarEm != "" {
			return nil, AnexoBaixado{}, errors.New("salvar_em só no MCP local")
		}
		out.Conteudo = base64.StdEncoding.EncodeToString(b)
		return nil, out, nil
	}
	out.Caminho = p
	if in.SalvarEm != "" {
		if !filepath.IsAbs(in.SalvarEm) {
			return nil, AnexoBaixado{}, fmt.Errorf("salvar_em %q não é absoluto", in.SalvarEm)
		}
		dst, err := os.OpenFile(in.SalvarEm, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, AnexoBaixado{}, err
		}
		_, err = dst.Write(b)
		if cerr := dst.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, AnexoBaixado{}, err
		}
		out.SalvoEm = in.SalvarEm
	}
	if in.Conteudo {
		out.Conteudo = base64.StdEncoding.EncodeToString(b)
	}
	return nil, out, nil
}

func (f *Ferramentas) removerAnexo(ctx context.Context, req *mcp.CallToolRequest, in PedidoAnexo) (*mcp.CallToolResult, Anexos, error) {
	if err := f.a.RemoverAnexo(autor(ctx, req), in.ID, in.Nome); err != nil {
		return nil, Anexos{}, err
	}
	l, err := f.lista(in.ID)
	return nil, l, err
}
