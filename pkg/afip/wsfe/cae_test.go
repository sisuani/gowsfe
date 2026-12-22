package wsfe

import (
	"strings"
	"testing"
)

const caeAprobadoResp = `<FECAESolicitarResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAESolicitarResult>
<FeCabResp><Cuit>20285142084</Cuit><PtoVta>3</PtoVta><CbteTipo>8</CbteTipo><FchProceso>20261111</FchProceso><CantReg>1</CantReg><Resultado>A</Resultado><Reproceso>N</Reproceso></FeCabResp>
<FeDetResp><FECAEDetResponse><Concepto>1</Concepto><DocTipo>99</DocTipo><DocNro>0</DocNro><CbteDesde>20</CbteDesde><CbteHasta>20</CbteHasta><CbteFch>20261111</CbteFch><Resultado>A</Resultado>
<CAE>76123456789012</CAE><CAEFchVto>20261121</CAEFchVto></FECAEDetResponse></FeDetResp>
</FECAESolicitarResult></FECAESolicitarResponse>`

func notaCreditoB() *CaeRequest {
	req := &CaeRequest{
		DocTipo:     99,
		CbteDesde:   20,
		CbteHasta:   20,
		CbteFch:     "20261111",
		ImpTotal:    121,
		ImpNeto:     100,
		ImpIVA:      21,
		CbteTipoRef: 6,
		CbteNroRef:  10,
	}
	req.IvasArray = append(req.IvasArray, struct {
		ID      int32   `json:"id"`
		BaseImp float64 `json:"baseImp"`
		Importe float64 `json:"importe"`
	}{ID: 5, BaseImp: 100, Importe: 21})
	return req
}

func cbteAsocXML(t *testing.T, req string) string {
	t.Helper()
	i := indexOrFail(t, req, "<CbteAsoc>")
	j := indexOrFail(t, req, "</CbteAsoc>")
	return req[i:j]
}

// NC de una factura emitida en otro PV (p.ej. CAEA): el asociado lleva su propio PV y fecha.
func TestCaeRequestNotaCreditoAsociadoOtroPV(t *testing.T) {
	var gotReq string
	s, done := newTestService(t, soapEnvelope(caeAprobadoResp), &gotReq)
	defer done()

	req := notaCreditoB()
	req.CbtePtoVtaRef = 5
	req.CbteFchRef = "20261103"

	cae, vto, err := s.CaeRequest(&CabRequest{Cuit: 20285142084, PtoVta: 3, CbteTipo: 8}, req)
	if err != nil || cae != "76123456789012" || vto != "20261121" {
		t.Fatalf("cae=%q vto=%q err=%v", cae, vto, err)
	}

	asoc := cbteAsocXML(t, gotReq)
	for _, want := range []string{"<PtoVta>5</PtoVta>", "<Nro>10</Nro>", "<Tipo>6</Tipo>", "<CbteFch>20261103</CbteFch>"} {
		if !strings.Contains(asoc, want) {
			t.Errorf("CbteAsoc sin %s: %s", want, asoc)
		}
	}
}

// Sin datos del asociado: PV de la cabecera y sin fecha (antes se mandaba la fecha de la NC).
func TestCaeRequestNotaCreditoAsociadoDefaults(t *testing.T) {
	var gotReq string
	s, done := newTestService(t, soapEnvelope(caeAprobadoResp), &gotReq)
	defer done()

	if _, _, err := s.CaeRequest(&CabRequest{Cuit: 20285142084, PtoVta: 3, CbteTipo: 8}, notaCreditoB()); err != nil {
		t.Fatal(err)
	}

	asoc := cbteAsocXML(t, gotReq)
	if !strings.Contains(asoc, "<PtoVta>3</PtoVta>") {
		t.Errorf("CbteAsoc debería usar el PV de la cabecera: %s", asoc)
	}
	if strings.Contains(asoc, "CbteFch") {
		t.Errorf("CbteAsoc no debería informar fecha: %s", asoc)
	}
}

func TestCaeRequestFechaAsociadoInvalida(t *testing.T) {
	s, done := newTestService(t, soapEnvelope(caeAprobadoResp), nil)
	defer done()

	req := notaCreditoB()
	req.CbteFchRef = "2026-11-03"
	if _, _, err := s.CaeRequest(&CabRequest{Cuit: 20285142084, PtoVta: 3, CbteTipo: 8}, req); err == nil {
		t.Fatal("se esperaba error por cbteFchRef inválido")
	}
}

// Clase C (NC C y ND C): no se informa IVA (1443).
func TestCaeRequestClaseCSinIva(t *testing.T) {
	for _, tipo := range []int32{NotaCreditoC, 12} {
		var gotReq string
		s, done := newTestService(t, soapEnvelope(caeAprobadoResp), &gotReq)
		if _, _, err := s.CaeRequest(&CabRequest{Cuit: 20285142084, PtoVta: 3, CbteTipo: tipo}, notaCreditoB()); err != nil {
			t.Fatal(err)
		}
		done()
		if strings.Contains(gotReq, "<AlicIva>") {
			t.Errorf("tipo %d no debería informar IVA", tipo)
		}
	}
}
