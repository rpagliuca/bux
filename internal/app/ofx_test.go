package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOFXParaCSV(t *testing.T) {
	dir := t.TempDir()
	ofx := `OFXHEADER:100
<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><BANKTRANLIST>
<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20261205120000[-3:BRT]<TRNAMT>-123.45<FITID>abc1<MEMO>Pagamento de boleto
<STMTTRN><TRNTYPE>CREDIT<DTPOSTED>20261206<TRNAMT>1000,00<FITID>abc2<NAME>Fulano<MEMO>Transferência recebida</STMTTRN>
</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`
	os.WriteFile(filepath.Join(dir, "x.ofx"), []byte(ofx), 0o644)
	n, err := OFXParaCSV(filepath.Join(dir, "x.ofx"), filepath.Join(dir, "x.csv"))
	if err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "x.csv"))
	for _, e := range []string{"05/12/2026,-123.45,abc1,Pagamento de boleto", "06/12/2026,1000.00,abc2,Fulano - Transferência recebida"} {
		if !strings.Contains(string(b), e) {
			t.Errorf("sem %q:\n%s", e, b)
		}
	}
	if m := mediana([]int64{100, 9000, 120}); m != 120 {
		t.Errorf("mediana %d", m)
	}
}
