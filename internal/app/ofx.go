package app

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var (
	reInicio    = regexp.MustCompile(`(?i)<STMTTRN>`)
	reFim       = regexp.MustCompile(`(?i)</STMTTRN>|</BANKTRANLIST>`)
	reCampo     = regexp.MustCompile(`(?is)<(DTPOSTED|TRNAMT|FITID|MEMO|NAME)>([^<\r\n]*)`)
)

// OFXParaCSV converte um extrato OFX (SGML ou XML) no CSV que as regras de
// exemplo esperam: Data (dd/mm/aaaa), Valor (ponto decimal), Identificador, Descrição.
func OFXParaCSV(ofx, destino string) (int, error) {
	dados, err := os.ReadFile(ofx)
	if err != nil {
		return 0, err
	}
	f, err := os.Create(destino)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"Data", "Valor", "Identificador", "Descrição"})
	n := 0
	partes := reInicio.Split(string(dados), -1)
	for _, t := range partes[1:] {
		if loc := reFim.FindStringIndex(t); loc != nil {
			t = t[:loc[0]]
		}
		c := map[string]string{}
		for _, m := range reCampo.FindAllStringSubmatch(t, -1) {
			c[strings.ToUpper(m[1])] = strings.TrimSpace(m[2])
		}
		d := c["DTPOSTED"]
		if len(d) < 8 || c["TRNAMT"] == "" {
			continue
		}
		desc := c["MEMO"]
		if desc == "" {
			desc = c["NAME"]
		} else if c["NAME"] != "" && !strings.Contains(desc, c["NAME"]) {
			desc = c["NAME"] + " - " + desc
		}
		valor := strings.ReplaceAll(c["TRNAMT"], ",", ".")
		w.Write([]string{fmt.Sprintf("%s/%s/%s", d[6:8], d[4:6], d[0:4]), valor, c["FITID"], desc})
		n++
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return n, err
	}
	if n == 0 {
		return 0, errors.New("nenhuma transação encontrada no OFX")
	}
	return n, nil
}
