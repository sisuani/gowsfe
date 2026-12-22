package wsfe

import (
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hooklift/gowsdl/soap"
)

// newTestService crea un Service apuntando a un servidor SOAP falso que responde `response`
// y guarda el body del request en *gotRequest.
func newTestService(t *testing.T, response string, gotRequest *string) (*Service, func()) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := ioutil.ReadAll(r.Body)
		if gotRequest != nil {
			*gotRequest = string(body)
		}
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.Write([]byte(response))
	}))
	s := &Service{
		environment: TESTING,
		serviceSoap: NewServiceSoap(soap.NewClient(ts.URL)),
		token:       "TOKEN",
		sign:        "SIGN",
	}
	return s, ts.Close
}

func soapEnvelope(body string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xsd="http://www.w3.org/2001/XMLSchema">
<soap:Body>` + body + `</soap:Body></soap:Envelope>`
}

func validRegRequest() *CaeaRegRequest {
	req := &CaeaRegRequest{
		CAEA:         "21064126523746",
		CbteFchHsGen: "20110211103000",
		DocTipo:      99,
		CbteDesde:    33,
		CbteFch:      "20110211",
		ImpTotal:     121,
		ImpNeto:      100,
		ImpIVA:       21,
	}
	req.IvasArray = append(req.IvasArray, struct {
		ID      int32   `json:"id"`
		BaseImp float64 `json:"baseImp"`
		Importe float64 `json:"importe"`
	}{ID: 5, BaseImp: 100, Importe: 21})
	return req
}

func indexOrFail(t *testing.T, s, sub string) int {
	t.Helper()
	i := strings.Index(s, sub)
	if i < 0 {
		t.Fatalf("no se encontró %q en el request:\n%s", sub, s)
	}
	return i
}

func TestCaeaRegInformativoAprobado(t *testing.T) {
	var gotReq string
	resp := soapEnvelope(`<FECAEARegInformativoResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAEARegInformativoResult>
<FeCabResp><Cuit>23000000004</Cuit><PtoVta>9800</PtoVta><CbteTipo>6</CbteTipo><FchProceso>20110306</FchProceso><CantReg>1</CantReg><Resultado>A</Resultado><Reproceso>N</Reproceso></FeCabResp>
<FeDetResp><FECAEADetResponse><Concepto>1</Concepto><DocTipo>99</DocTipo><DocNro>0</DocNro><CbteDesde>33</CbteDesde><CbteHasta>33</CbteHasta><CbteFch>20110211</CbteFch><Resultado>A</Resultado>
<Observaciones><Obs><Code>1500</Code><Msg>observado</Msg></Obs></Observaciones><CAEA>21064126523746</CAEA></FECAEADetResponse></FeDetResp>
</FECAEARegInformativoResult></FECAEARegInformativoResponse>`)

	s, done := newTestService(t, resp, &gotReq)
	defer done()

	cab := &CabRequest{Cuit: 23000000004, PtoVta: 9800, CbteTipo: 6}
	req := validRegRequest()
	req.CbteTipoRef = 6
	req.CbteNroRef = 10
	req.CbtePtoVtaRef = 2
	req.CbteFchRef = "20110201"

	res, err := s.CaeaRegInformativo(cab, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Resultado != "A" || res.CAEA != "21064126523746" || res.CbteDesde != 33 || res.FchProceso != "20110306" {
		t.Fatalf("resultado inesperado: %+v", res)
	}
	if len(res.Observaciones) != 1 || res.Observaciones[0].Code != 1500 {
		t.Fatalf("observaciones inesperadas: %+v", res.Observaciones)
	}

	// El request debe llevar CAEA y CbteFchHsGen al final del detalle (extensión de FEDetRequest).
	iCbteFch := indexOrFail(t, gotReq, "<CbteFch>20110211</CbteFch>")
	iIva := indexOrFail(t, gotReq, "<Iva>")
	iCAEA := indexOrFail(t, gotReq, "<CAEA>21064126523746</CAEA>")
	iHsGen := indexOrFail(t, gotReq, "<CbteFchHsGen>20110211103000</CbteFchHsGen>")
	if !(iCbteFch < iIva && iIva < iCAEA && iCAEA < iHsGen) {
		t.Fatalf("orden de elementos incorrecto en el request:\n%s", gotReq)
	}
	indexOrFail(t, gotReq, "<CbteHasta>33</CbteHasta>")
	indexOrFail(t, gotReq, "<Concepto>1</Concepto>")
	indexOrFail(t, gotReq, "<MonId>PES</MonId>")
	// Comprobante asociado con su propio PV y fecha.
	indexOrFail(t, gotReq, "<CbteAsoc><Tipo>6</Tipo><PtoVta>2</PtoVta><Nro>10</Nro><CbteFch>20110201</CbteFch></CbteAsoc>")
}

func TestCaeaRegInformativoRechazado(t *testing.T) {
	// Ejemplo del manual: el detalle vuelve con el CAEA pero Resultado R y error 700.
	resp := soapEnvelope(`<FECAEARegInformativoResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAEARegInformativoResult>
<FeCabResp><Cuit>23000000004</Cuit><PtoVta>9800</PtoVta><CbteTipo>0</CbteTipo><FchProceso>20110306</FchProceso><CantReg>1</CantReg><Resultado>R</Resultado><Reproceso>N</Reproceso></FeCabResp>
<FeDetResp><FECAEADetResponse><Concepto>1</Concepto><DocTipo>80</DocTipo><DocNro>30000000007</DocNro><CbteDesde>34</CbteDesde><CbteHasta>34</CbteHasta><CbteFch>20110211</CbteFch><Resultado>R</Resultado><CAEA>21064126523746</CAEA></FECAEADetResponse></FeDetResp>
<Errors><Err><Code>700</Code><Msg>Campo CbteTipo no se corresponde</Msg></Err></Errors>
</FECAEARegInformativoResult></FECAEARegInformativoResponse>`)

	s, done := newTestService(t, resp, nil)
	defer done()

	res, err := s.CaeaRegInformativo(&CabRequest{Cuit: 23000000004, PtoVta: 9800, CbteTipo: 6}, validRegRequest())
	if err != nil {
		t.Fatal(err)
	}
	if res.Resultado != "R" {
		t.Fatalf("se esperaba rechazo, resultado: %+v", res)
	}
	if len(res.Errores) != 1 || res.Errores[0].Code != 700 {
		t.Fatalf("errores inesperados: %+v", res.Errores)
	}
}

func TestCaeaRegInformativoSoloErrores(t *testing.T) {
	// Error de autenticación: sin FeCabResp ni FeDetResp.
	resp := soapEnvelope(`<FECAEARegInformativoResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAEARegInformativoResult>
<Errors><Err><Code>600</Code><Msg>ValidacionDeToken</Msg></Err></Errors>
</FECAEARegInformativoResult></FECAEARegInformativoResponse>`)

	s, done := newTestService(t, resp, nil)
	defer done()

	res, err := s.CaeaRegInformativo(&CabRequest{Cuit: 23000000004, PtoVta: 9800, CbteTipo: 6}, validRegRequest())
	if err != nil {
		t.Fatal(err)
	}
	if res.Resultado != "R" || len(res.Errores) != 1 || res.Errores[0].Code != 600 {
		t.Fatalf("resultado inesperado: %+v", res)
	}
}

func TestCaeaRegInformativoTipoCSinIva(t *testing.T) {
	var gotReq string
	resp := soapEnvelope(`<FECAEARegInformativoResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAEARegInformativoResult>
<FeCabResp><Resultado>A</Resultado></FeCabResp>
<FeDetResp><FECAEADetResponse><Resultado>A</Resultado><CAEA>21064126523746</CAEA></FECAEADetResponse></FeDetResp>
</FECAEARegInformativoResult></FECAEARegInformativoResponse>`)

	s, done := newTestService(t, resp, &gotReq)
	defer done()

	req := validRegRequest()
	req.ImpNeto = 121
	req.ImpIVA = 0
	if _, err := s.CaeaRegInformativo(&CabRequest{Cuit: 23000000004, PtoVta: 9800, CbteTipo: 13}, req); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(gotReq, "<Iva>") {
		t.Fatalf("un comprobante C no debe informar IVA (1443):\n%s", gotReq)
	}
}

func TestCaeaRegInformativoValidaciones(t *testing.T) {
	s := &Service{}
	cab := &CabRequest{Cuit: 23000000004, PtoVta: 9800, CbteTipo: 6}

	casos := map[string]func(r *CaeaRegRequest){
		"sin CbteFchHsGen":      func(r *CaeaRegRequest) { r.CbteFchHsGen = "" },
		"CbteFchHsGen corto":    func(r *CaeaRegRequest) { r.CbteFchHsGen = "201102111030" },
		"CAEA inválido":         func(r *CaeaRegRequest) { r.CAEA = "123" },
		"CbteFch inválida":      func(r *CaeaRegRequest) { r.CbteFch = "2011-02-11" },
		"sin número":            func(r *CaeaRegRequest) { r.CbteDesde = 0 },
		"hasta menor que desde": func(r *CaeaRegRequest) { r.CbteHasta = 10 },
	}
	for nombre, modificar := range casos {
		req := validRegRequest()
		modificar(req)
		if _, err := s.CaeaRegInformativo(cab, req); err == nil {
			t.Errorf("%s: se esperaba error de validación", nombre)
		}
	}
}

func TestCaeaObtenerYaOtorgado(t *testing.T) {
	calls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := ioutil.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		if strings.Contains(string(body), "FECAEASolicitar") {
			w.Write([]byte(soapEnvelope(`<FECAEASolicitarResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAEASolicitarResult>
<ResultGet><Periodo>201011</Periodo><Orden>1</Orden></ResultGet>
<Errors><Err><Code>15008</Code><Msg>Existe un CAEA otorgado</Msg></Err></Errors>
</FECAEASolicitarResult></FECAEASolicitarResponse>`)))
			return
		}
		w.Write([]byte(soapEnvelope(`<FECAEAConsultarResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAEAConsultarResult>
<ResultGet><CAEA>12345678901234</CAEA><Periodo>201011</Periodo><Orden>1</Orden><FchVigDesde>20101101</FchVigDesde><FchVigHasta>20101115</FchVigHasta><FchTopeInf>20101215</FchTopeInf><FchProceso>20101028</FchProceso></ResultGet>
</FECAEAConsultarResult></FECAEAConsultarResponse>`)))
	}))
	defer ts.Close()

	s := &Service{serviceSoap: NewServiceSoap(soap.NewClient(ts.URL))}
	res, err := s.CaeaObtener(&CaeaRequest{Cuit: 23000000004, Periodo: 201011, Orden: 1})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || !res.Existente || res.CAEA != "12345678901234" || res.FchTopeInf != "20101215" {
		t.Fatalf("resultado inesperado (calls=%d): %+v", calls, res)
	}
}

func TestCaeaSolicitarError(t *testing.T) {
	resp := soapEnvelope(`<FECAEASolicitarResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAEASolicitarResult>
<Errors><Err><Code>15006</Code><Msg>fuera de plazo</Msg></Err></Errors>
</FECAEASolicitarResult></FECAEASolicitarResponse>`)
	s, done := newTestService(t, resp, nil)
	defer done()

	_, err := s.CaeaObtener(&CaeaRequest{Cuit: 23000000004, Periodo: 201011, Orden: 2})
	afipErr, ok := err.(*AfipError)
	if !ok || afipErr.Code != CodeCaeaFueraDePlazo {
		t.Fatalf("se esperaba AfipError 15006, se obtuvo %v", err)
	}

	if _, err := s.CaeaSolicitar(&CaeaRequest{Cuit: 1, Periodo: 201013, Orden: 1}); err == nil {
		t.Fatal("periodo inválido debería fallar")
	}
	if _, err := s.CaeaSolicitar(&CaeaRequest{Cuit: 1, Periodo: 201011, Orden: 3}); err == nil {
		t.Fatal("orden inválido debería fallar")
	}
}

func TestCaeaSinMovimientoInformarYaInformado(t *testing.T) {
	resp := soapEnvelope(`<FECAEASinMovimientoInformarResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAEASinMovimientoInformarResult>
<CAEA>12345678901234</CAEA><PtoVta>9800</PtoVta>
<Errors><Err><Code>1209</Code><Msg>ya fue notificado</Msg></Err></Errors>
</FECAEASinMovimientoInformarResult></FECAEASinMovimientoInformarResponse>`)
	s, done := newTestService(t, resp, nil)
	defer done()

	res, err := s.CaeaSinMovimientoInformar(&CaeaSinMovRequest{Cuit: 23000000004, PtoVta: 9800, CAEA: "12345678901234"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.YaInformado || res.Resultado != "A" {
		t.Fatalf("resultado inesperado: %+v", res)
	}
}
