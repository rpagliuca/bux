package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Anexos de uma ocorrência (boleto, fatura, comprovante) ficam em
// <dados>/anexos/<id da ocorrência>/<nome do arquivo>, versionados com o resto dos dados.

const limiteAnexo = 20 << 20

func (a *App) dirAnexos(id int64) string {
	return filepath.Join(a.Dados, "anexos", strconv.FormatInt(id, 10))
}

// nomeAnexo valida o nome do arquivo: sem pasta, sem começar com ponto.
func nomeAnexo(nome string) (string, error) {
	nome = strings.TrimSpace(nome)
	if nome == "" || nome != filepath.Base(nome) || strings.HasPrefix(nome, ".") || strings.ContainsAny(nome, "/\\") {
		return "", fmt.Errorf("nome de arquivo inválido %q", nome)
	}
	return nome, nil
}

// Anexos lista os arquivos anexados à ocorrência.
func (a *App) Anexos(id int64) ([]string, error) {
	l, err := os.ReadDir(a.dirAnexos(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range l {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// TodosOsAnexos devolve {id da ocorrência: arquivos}, para a lista de ocorrências.
func (a *App) TodosOsAnexos() map[int64][]string {
	out := map[int64][]string{}
	l, err := os.ReadDir(filepath.Join(a.Dados, "anexos"))
	if err != nil {
		return out
	}
	for _, e := range l {
		id, err := strconv.ParseInt(e.Name(), 10, 64)
		if err != nil || !e.IsDir() {
			continue
		}
		if arqs, _ := a.Anexos(id); len(arqs) > 0 {
			out[id] = arqs
		}
	}
	return out
}

// CaminhoAnexo devolve o caminho do arquivo anexado, se existir.
func (a *App) CaminhoAnexo(id int64, nome string) (string, error) {
	nome, err := nomeAnexo(nome)
	if err != nil {
		return "", err
	}
	p := filepath.Join(a.dirAnexos(id), nome)
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("anexo %q não encontrado", nome)
	}
	return p, nil
}

// Anexar grava o arquivo na pasta da ocorrência (substitui um de mesmo nome).
func (a *App) Anexar(ctx context.Context, id int64, nome string, conteudo io.Reader) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ref := fmt.Sprintf("ocorrencia:%d", id)
	alvo := ref
	if o, e := a.Banco.Obter(id); e == nil {
		alvo = o.ContaNome + " " + o.Competencia
	}
	defer func() { a.Registrar(ctx, "anexar", alvo, ref, nil, nome, err) }()
	if nome, err = nomeAnexo(nome); err != nil {
		return err
	}
	if _, err = a.Banco.Obter(id); err != nil {
		return err
	}
	dir := a.dirAnexos(id)
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".envio-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, io.LimitReader(conteudo, limiteAnexo+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n > limiteAnexo {
		return errors.New("arquivo maior que 20 MB")
	}
	if err = os.Rename(tmp.Name(), filepath.Join(dir, nome)); err != nil {
		return err
	}
	return a.commit(fmt.Sprintf("anexo %s na ocorrência %d", nome, id))
}

// RemoverAnexo apaga o arquivo anexado (continua no histórico do git dos dados).
func (a *App) RemoverAnexo(ctx context.Context, id int64, nome string) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ref := fmt.Sprintf("ocorrencia:%d", id)
	alvo := ref
	if o, e := a.Banco.Obter(id); e == nil {
		alvo = o.ContaNome + " " + o.Competencia
	}
	defer func() { a.Registrar(ctx, "remover_anexo", alvo, ref, nil, nome, err) }()
	if nome, err = nomeAnexo(nome); err != nil {
		return err
	}
	p := filepath.Join(a.dirAnexos(id), nome)
	if err = os.Remove(p); err != nil {
		return fmt.Errorf("anexo %q não encontrado", nome)
	}
	os.Remove(a.dirAnexos(id)) // só some se ficou vazia
	return a.commit(fmt.Sprintf("anexo %s removido da ocorrência %d", nome, id))
}
