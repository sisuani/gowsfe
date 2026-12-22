package wsfe

// Métodos de WSFEv1 para la modalidad CAEA (RG 4291 / RG 5782).
// Referencia: "Manual para el desarrollador - RG 4291 – Proyecto FE v4.7" (ARCA, 01/09/2026).
//
// Desde la RG 5782/2025 el CAEA es exclusivamente un régimen de CONTINGENCIA:
//   - el punto de venta CAEA debe compartir domicilio con un PV CAE / Controlador Fiscal (15016/15017),
//   - CbteFchHsGen (fecha y hora de generación del comprobante) es obligatorio al informar (1440),
//   - cada CAEA otorgado debe rendirse (FECAEARegInformativo) o informarse sin movimiento
//     (FECAEASinMovimientoInformar) por cada PV CAEA; adeudar 2 quincenas consecutivas o 4
//     alternadas genera la observación 15014.

import (
	"fmt"
	"strconv"
	"strings"
)

// Códigos de ARCA relevantes para CAEA.
const (
	CodeCaeaYaOtorgado      int32 = 15008 // FECAEASolicitar: ya existe un CAEA para el periodo/orden
	CodeCaeaFueraDePlazo    int32 = 15006 // FECAEASolicitar: fuera del plazo de solicitud
	CodeSinMovYaInformado   int32 = 1209  // FECAEASinMovimientoInformar: el PV ya fue informado sin movimiento
	CodeSinMovNoRegistrado  int32 = 10102 // FECAEASinMovimientoConsultar: el CAEA no figura sin movimientos
	CodeSinDatos            int32 = 602   // FECompConsultar / FEParamGetPtosVenta: no existen datos
	CodeNumeroNoCorrelativo int32 = 703   // FECAEARegInformativo: el número debe ser último informado + 1
)

// AfipError es un error devuelto por ARCA en el nodo <Errors>.
// Code es el código del primer error; Msg concatena todos los errores recibidos.
type AfipError struct {
	Code int32
	Msg  string
}

func (e *AfipError) Error() string {
	return fmt.Sprintf("%d - %s", e.Code, e.Msg)
}

// Mensaje es una observación, error o evento devuelto por ARCA.
type Mensaje struct {
	Code int32  `json:"Code"`
	Msg  string `json:"Msg"`
}

func errorsToAfipError(errs *ArrayOfErr) error {
	if errs == nil || len(errs.Err) == 0 {
		return nil
	}
	msgs := make([]string, 0, len(errs.Err))
	for _, e := range errs.Err {
		if e != nil {
			msgs = append(msgs, fmt.Sprintf("%d - %s", e.Code, e.Msg))
		}
	}
	code := int32(0)
	if errs.Err[0] != nil {
		code = errs.Err[0].Code
	}
	return &AfipError{Code: code, Msg: strings.Join(msgs, "; ")}
}

func errorsToMensajes(errs *ArrayOfErr) []Mensaje {
	res := make([]Mensaje, 0)
	if errs == nil {
		return res
	}
	for _, e := range errs.Err {
		if e != nil {
			res = append(res, Mensaje{Code: e.Code, Msg: e.Msg})
		}
	}
	return res
}

func obsToMensajes(obs *ArrayOfObs) []Mensaje {
	res := make([]Mensaje, 0)
	if obs == nil {
		return res
	}
	for _, o := range obs.Obs {
		if o != nil {
			res = append(res, Mensaje{Code: o.Code, Msg: o.Msg})
		}
	}
	return res
}

func evtToMensajes(evts *ArrayOfEvt) []Mensaje {
	res := make([]Mensaje, 0)
	if evts == nil {
		return res
	}
	for _, e := range evts.Evt {
		if e != nil {
			res = append(res, Mensaje{Code: e.Code, Msg: e.Msg})
		}
	}
	return res
}

// soapError traduce los errores de comunicación (timeout incluido) igual que GetUltimoComp/CaeRequest.
func soapError(err error) error {
	if isTimeoutError(err) {
		return fmt.Errorf("timeout: el servicio AFIP no respondió en %s", RequestTimeout)
	}
	return err
}

func isDigits(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// esTipoC indica si el tipo de comprobante es clase C (no debe informar array de IVA, código 1443).
func esTipoC(cbteTipo int32) bool {
	switch cbteTipo {
	case 11, 12, 13, 15, 211, 212, 213:
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// FECAEASolicitar / FECAEAConsultar
// ---------------------------------------------------------------------------

// CaeaRequest es el request para FECAEASolicitar / FECAEAConsultar.
type CaeaRequest struct {
	Cuit    int64 `json:"cuit"`
	Periodo int32 `json:"periodo"` // yyyymm
	Orden   int16 `json:"orden"`   // 1 = días 1-15, 2 = días 16-fin de mes
}

// CaeaResult son los datos de un CAEA otorgado.
// Los nombres JSON se mantienen iguales a los de ARCA (CAEA, Periodo, Orden, ...).
type CaeaResult struct {
	CAEA          string    `json:"CAEA"`
	Periodo       int32     `json:"Periodo"`
	Orden         int16     `json:"Orden"`
	FchVigDesde   string    `json:"FchVigDesde"` // yyyymmdd
	FchVigHasta   string    `json:"FchVigHasta"` // yyyymmdd
	FchTopeInf    string    `json:"FchTopeInf"`  // yyyymmdd, fecha tope para informar los comprobantes
	FchProceso    string    `json:"FchProceso"`  // yyyymmddhhmiss (en Consultar puede venir yyyymmdd)
	Observaciones []Mensaje `json:"Observaciones"`
	Eventos       []Mensaje `json:"Eventos"`
	// Existente es true cuando el CAEA ya estaba otorgado y se recuperó con FECAEAConsultar.
	Existente bool `json:"Existente"`
}

func (req *CaeaRequest) validate() error {
	if req.Cuit <= 0 {
		return fmt.Errorf("cuit inválido")
	}
	p := strconv.Itoa(int(req.Periodo))
	if !isDigits(p, 6) || p[4:] < "01" || p[4:] > "12" {
		return fmt.Errorf("periodo inválido %d, formato yyyymm", req.Periodo)
	}
	if req.Orden != 1 && req.Orden != 2 {
		return fmt.Errorf("orden inválido %d, valores permitidos 1 o 2", req.Orden)
	}
	return nil
}

func caeaGetToResult(get *FECAEAGet, evts *ArrayOfEvt) (*CaeaResult, error) {
	if get == nil || get.CAEA == "" {
		return nil, fmt.Errorf("respuesta sin CAEA")
	}
	return &CaeaResult{
		CAEA:          get.CAEA,
		Periodo:       get.Periodo,
		Orden:         get.Orden,
		FchVigDesde:   get.FchVigDesde,
		FchVigHasta:   get.FchVigHasta,
		FchTopeInf:    get.FchTopeInf,
		FchProceso:    get.FchProceso,
		Observaciones: obsToMensajes(get.Observaciones),
		Eventos:       evtToMensajes(evts),
	}, nil
}

// CaeaSolicitar solicita un CAEA para el periodo y orden indicados (FECAEASolicitar).
// Se puede solicitar desde 5 días corridos antes del inicio de la quincena hasta su último día (15006).
// Si ya existe un CAEA para ese periodo/orden ARCA devuelve 15008: ver CaeaObtener.
func (s *Service) CaeaSolicitar(req *CaeaRequest) (*CaeaResult, error) {
	if err := req.validate(); err != nil {
		return nil, err
	}

	resp, err := s.serviceSoap.FECAEASolicitar(&FECAEASolicitar{
		Auth:    s.getAuth(req.Cuit),
		Periodo: req.Periodo,
		Orden:   req.Orden,
	})
	if err != nil {
		return nil, soapError(err)
	}

	result := resp.FECAEASolicitarResult
	if result == nil {
		return nil, fmt.Errorf("respuesta vacía de FECAEASolicitar")
	}
	if err := errorsToAfipError(result.Errors); err != nil {
		return nil, err
	}
	return caeaGetToResult(result.ResultGet, result.Events)
}

// CaeaConsultar consulta un CAEA ya otorgado para el periodo y orden indicados (FECAEAConsultar).
func (s *Service) CaeaConsultar(req *CaeaRequest) (*CaeaResult, error) {
	if err := req.validate(); err != nil {
		return nil, err
	}

	resp, err := s.serviceSoap.FECAEAConsultar(&FECAEAConsultar{
		Auth:    s.getAuth(req.Cuit),
		Periodo: req.Periodo,
		Orden:   req.Orden,
	})
	if err != nil {
		return nil, soapError(err)
	}

	result := resp.FECAEAConsultarResult
	if result == nil {
		return nil, fmt.Errorf("respuesta vacía de FECAEAConsultar")
	}
	if err := errorsToAfipError(result.Errors); err != nil {
		return nil, err
	}
	res, err := caeaGetToResult(result.ResultGet, result.Events)
	if err != nil {
		return nil, err
	}
	res.Existente = true
	return res, nil
}

// CaeaObtener solicita el CAEA y, si ARCA responde que ya fue otorgado (15008),
// lo recupera con FECAEAConsultar. Es la operación recomendada para el cliente.
func (s *Service) CaeaObtener(req *CaeaRequest) (*CaeaResult, error) {
	res, err := s.CaeaSolicitar(req)
	if err == nil {
		return res, nil
	}
	if afipErr, ok := err.(*AfipError); ok && afipErr.Code == CodeCaeaYaOtorgado {
		return s.CaeaConsultar(req)
	}
	return nil, err
}

// ---------------------------------------------------------------------------
// FECAEARegInformativo
// ---------------------------------------------------------------------------

// CaeaRegRequest es el detalle de un comprobante emitido con CAEA para FECAEARegInformativo.
// Mismos campos que CaeRequest más CAEA, CbteFchHsGen y los datos del comprobante asociado.
type CaeaRegRequest struct {
	CAEA         string  `json:"caea"`         // 14 dígitos (782)
	CbteFchHsGen string  `json:"cbteFchHsGen"` // yyyymmddhhmiss, obligatorio para PV de contingencia (1440/1441)
	Concepto     int32   `json:"concepto"`     // 1 productos (default), 2 servicios, 3 ambos
	DocTipo      int32   `json:"docTipo"`
	DocNro       int64   `json:"docNro"`
	CbteDesde    int64   `json:"cbteDesde"` // debe ser el último informado + 1 (703)
	CbteHasta    int64   `json:"cbteHasta"` // si es 0 se usa CbteDesde
	CbteFch      string  `json:"cbteFch"`   // yyyymmdd, dentro de la vigencia del CAEA (702), N-5..N+5 de CbteFchHsGen (1445)
	ImpNeto      float64 `json:"impNeto"`
	ImpOpEx      float64 `json:"impOpEx"`
	ImpTotConc   float64 `json:"impTotConc"`
	ImpTotal     float64 `json:"impTotal"`
	ImpTrib      float64 `json:"impTrib"`
	ImpIVA       float64 `json:"impIVA"`
	IvasArray    []struct {
		ID      int32   `json:"id"`
		BaseImp float64 `json:"baseImp"`
		Importe float64 `json:"importe"`
	} `json:"ivasArray"`
	TributosArray []struct {
		ID      int16   `json:"id"`
		BaseImp float64 `json:"baseImp"`
		Desc    string  `json:"desc"`
		Alic    float64 `json:"Alic"`
		Importe float64 `json:"importe"`
	} `json:"tributosArray"`
	// Comprobante asociado (notas de crédito/débito).
	CbteTipoRef   int32  `json:"cbteTipoRef"`
	CbteNroRef    int64  `json:"cbteNroRef"`
	CbtePtoVtaRef int32  `json:"cbtePtoVtaRef"` // PV del comprobante asociado; si es 0 se usa el PV CAEA
	CbteFchRef    string `json:"cbteFchRef"`    // yyyymmdd del comprobante asociado (opcional)
	// Receptor y actividades.
	CondicionIVAReceptorId int32   `json:"condicionIVAReceptorId"`
	Actividades            []int64 `json:"actividades"`
}

// CaeaRegResult es el resultado de informar un comprobante emitido con CAEA.
// Resultado: "A" aprobado (con o sin observaciones), "R" rechazado.
type CaeaRegResult struct {
	Resultado     string    `json:"Resultado"`
	CAEA          string    `json:"CAEA"`
	PtoVta        int32     `json:"PtoVta"`
	CbteTipo      int32     `json:"CbteTipo"`
	CbteDesde     int64     `json:"CbteDesde"`
	CbteHasta     int64     `json:"CbteHasta"`
	CbteFch       string    `json:"CbteFch"`
	FchProceso    string    `json:"FchProceso"`
	Reproceso     string    `json:"Reproceso"`
	Observaciones []Mensaje `json:"Observaciones"`
	Errores       []Mensaje `json:"Errores"`
	Eventos       []Mensaje `json:"Eventos"`
}

func (r *CaeaRegRequest) validate(cab *CabRequest) error {
	if cab.Cuit <= 0 {
		return fmt.Errorf("cuit inválido")
	}
	if cab.PtoVta < 1 || cab.PtoVta > 99998 {
		return fmt.Errorf("ptoVta inválido %d (1300)", cab.PtoVta)
	}
	if cab.CbteTipo <= 0 {
		return fmt.Errorf("cbteTipo inválido %d (700)", cab.CbteTipo)
	}
	if !isDigits(r.CAEA, 14) {
		return fmt.Errorf("caea inválido %q, debe ser numérico de 14 posiciones (782)", r.CAEA)
	}
	if !isDigits(r.CbteFchHsGen, 14) {
		return fmt.Errorf("cbteFchHsGen inválido %q, obligatorio formato yyyymmddhhmiss (1440/1441)", r.CbteFchHsGen)
	}
	if !isDigits(r.CbteFch, 8) {
		return fmt.Errorf("cbteFch inválido %q, formato yyyymmdd (783)", r.CbteFch)
	}
	if r.CbteDesde < 1 || r.CbteDesde > 99999999 {
		return fmt.Errorf("cbteDesde inválido %d (784)", r.CbteDesde)
	}
	if r.CbteHasta != 0 && r.CbteHasta < r.CbteDesde {
		return fmt.Errorf("cbteHasta (%d) menor a cbteDesde (%d)", r.CbteHasta, r.CbteDesde)
	}
	if r.CbteFchRef != "" && !isDigits(r.CbteFchRef, 8) {
		return fmt.Errorf("cbteFchRef inválido %q, formato yyyymmdd", r.CbteFchRef)
	}
	return nil
}

// CaeaRegInformativo informa a ARCA un comprobante emitido con CAEA (FECAEARegInformativo).
//
// Reglas principales (manual v4.7):
//   - 703: el número debe ser el último informado + 1 para el PV/tipo (informar en orden).
//   - 704: la fecha no puede ser menor a la del último comprobante informado.
//   - 702: CbteFch dentro de la vigencia del CAEA; 1414: se puede informar una vez iniciada la vigencia.
//   - Fecha tope: FchTopeInf del CAEA.
//
// Retorna el resultado siempre que ARCA haya respondido (aprobado o rechazado).
// El error es distinto de nil solo si el request es inválido o falló la comunicación.
func (s *Service) CaeaRegInformativo(cabRequest *CabRequest, caeaReq *CaeaRegRequest) (*CaeaRegResult, error) {
	if err := caeaReq.validate(cabRequest); err != nil {
		return nil, err
	}

	concepto := caeaReq.Concepto
	if concepto == 0 {
		concepto = 1
	}
	cbteHasta := caeaReq.CbteHasta
	if cbteHasta == 0 {
		cbteHasta = caeaReq.CbteDesde
	}

	feDetRequest := FEDetRequest{
		Concepto:               concepto,
		DocTipo:                caeaReq.DocTipo,
		DocNro:                 caeaReq.DocNro,
		CbteDesde:              caeaReq.CbteDesde,
		CbteHasta:              cbteHasta,
		CbteFch:                caeaReq.CbteFch,
		ImpTotal:               BankersRounding(caeaReq.ImpTotal),
		ImpTotConc:             BankersRounding(caeaReq.ImpTotConc),
		ImpNeto:                BankersRounding(caeaReq.ImpNeto),
		ImpOpEx:                BankersRounding(caeaReq.ImpOpEx),
		ImpTrib:                BankersRounding(caeaReq.ImpTrib),
		ImpIVA:                 BankersRounding(caeaReq.ImpIVA),
		MonId:                  "PES",
		MonCotiz:               1,
		CanMisMonExt:           "N", // con MonId = PES no informar o informar N
		CondicionIVAReceptorId: caeaReq.CondicionIVAReceptorId,
	}

	// IVA: no informar para comprobantes clase C (1443); obligatorio si ImpIVA > 0 (715).
	if !esTipoC(cabRequest.CbteTipo) && (caeaReq.ImpIVA > 0 || caeaReq.ImpNeto > 0) {
		ivas := make([]*AlicIva, 0, len(caeaReq.IvasArray))
		for _, iva := range caeaReq.IvasArray {
			ivas = append(ivas, &AlicIva{Id: iva.ID, BaseImp: BankersRounding(iva.BaseImp), Importe: BankersRounding(iva.Importe)})
		}
		if len(ivas) > 0 {
			feDetRequest.Iva = &ArrayOfAlicIva{AlicIva: ivas}
		}
	}

	// Comprobante asociado (NC/ND).
	if caeaReq.CbteNroRef > 0 && caeaReq.CbteTipoRef > 0 {
		ptoVtaRef := caeaReq.CbtePtoVtaRef
		if ptoVtaRef == 0 {
			ptoVtaRef = cabRequest.PtoVta
		}
		cuit := ""
		if caeaReq.DocNro > 0 {
			docStr := strconv.FormatInt(caeaReq.DocNro, 10)
			if len(docStr) == 11 {
				cuit = docStr
			}
		}
		feDetRequest.CbtesAsoc = &ArrayOfCbteAsoc{
			CbteAsoc: []*CbteAsoc{{
				Tipo:    caeaReq.CbteTipoRef,
				PtoVta:  ptoVtaRef,
				Nro:     caeaReq.CbteNroRef,
				Cuit:    cuit,
				CbteFch: caeaReq.CbteFchRef,
			}},
		}
	}

	tributos := make([]*Tributo, 0, len(caeaReq.TributosArray))
	for _, t := range caeaReq.TributosArray {
		tributos = append(tributos, &Tributo{
			Id:      t.ID,
			BaseImp: BankersRounding(t.BaseImp),
			Desc:    t.Desc,
			Alic:    t.Alic,
			Importe: BankersRounding(t.Importe),
		})
	}
	if len(tributos) > 0 {
		feDetRequest.Tributos = &ArrayOfTributo{Tributo: tributos}
	}

	if len(caeaReq.Actividades) > 0 {
		actividades := make([]*Actividad, 0, len(caeaReq.Actividades))
		for _, id := range caeaReq.Actividades {
			actividades = append(actividades, &Actividad{Id: id})
		}
		feDetRequest.Actividades = &ArrayOfActividad{Actividad: actividades}
	}

	feCAEARequest := FECAEARequest{
		FeCabReq: &FECAEACabRequest{
			FECabRequest: &FECabRequest{
				CantReg:  1,
				PtoVta:   cabRequest.PtoVta,
				CbteTipo: cabRequest.CbteTipo,
			},
		},
		FeDetReq: &ArrayOfFECAEADetRequest{
			FECAEADetRequest: []*FECAEADetRequest{{
				FEDetRequest: &feDetRequest,
				CAEA:         caeaReq.CAEA,
				CbteFchHsGen: caeaReq.CbteFchHsGen,
			}},
		},
	}

	resp, err := s.serviceSoap.FECAEARegInformativo(&FECAEARegInformativo{
		Auth:            s.getAuth(cabRequest.Cuit),
		FeCAEARegInfReq: &feCAEARequest,
	})
	if err != nil {
		return nil, soapError(err)
	}

	result := resp.FECAEARegInformativoResult
	if result == nil {
		return nil, fmt.Errorf("respuesta vacía de FECAEARegInformativo")
	}

	res := &CaeaRegResult{
		CAEA:          caeaReq.CAEA,
		PtoVta:        cabRequest.PtoVta,
		CbteTipo:      cabRequest.CbteTipo,
		CbteDesde:     caeaReq.CbteDesde,
		CbteHasta:     cbteHasta,
		CbteFch:       caeaReq.CbteFch,
		Observaciones: make([]Mensaje, 0),
		Errores:       errorsToMensajes(result.Errors),
		Eventos:       evtToMensajes(result.Events),
	}

	if cab := result.FeCabResp; cab != nil && cab.FECabResponse != nil {
		res.Resultado = cab.Resultado
		res.FchProceso = cab.FchProceso
		res.Reproceso = cab.Reproceso
	}

	if det := result.FeDetResp; det != nil && len(det.FECAEADetResponse) > 0 && det.FECAEADetResponse[0] != nil {
		d := det.FECAEADetResponse[0]
		if d.CAEA != "" {
			res.CAEA = d.CAEA
		}
		if d.FEDetResponse != nil {
			// El resultado del detalle es el que vale para el comprobante.
			if d.Resultado != "" {
				res.Resultado = d.Resultado
			}
			if d.CbteFch != "" {
				res.CbteFch = d.CbteFch
			}
			res.Observaciones = obsToMensajes(d.Observaciones)
		}
	}

	// Errores a nivel cabecera (o respuesta sin resultado) = rechazo.
	if len(res.Errores) > 0 || res.Resultado == "" {
		res.Resultado = "R"
	}

	return res, nil
}

// ---------------------------------------------------------------------------
// FECAEASinMovimientoInformar / FECAEASinMovimientoConsultar
// ---------------------------------------------------------------------------

// CaeaSinMovRequest es el request para FECAEASinMovimientoInformar / FECAEASinMovimientoConsultar.
type CaeaSinMovRequest struct {
	Cuit   int64  `json:"cuit"`
	PtoVta int32  `json:"ptoVta"`
	CAEA   string `json:"caea"`
}

// CaeaSinMovResult es el resultado de informar un PV sin movimiento para un CAEA.
type CaeaSinMovResult struct {
	CAEA       string `json:"CAEA"`
	PtoVta     int32  `json:"PtoVta"`
	FchProceso string `json:"FchProceso"`
	Resultado  string `json:"Resultado"` // "A" / "R"
	// YaInformado es true cuando ARCA respondió 1209 (el PV ya había sido informado sin movimiento).
	YaInformado bool      `json:"YaInformado"`
	Eventos     []Mensaje `json:"Eventos"`
}

// CaeaSinMovimientoInformar informa que un CAEA no tuvo movimientos en un punto de venta.
// Sólo se puede enviar una vez iniciada la vigencia del CAEA (1203). Si ya había sido informado
// (1209) se considera exitoso y se marca YaInformado.
func (s *Service) CaeaSinMovimientoInformar(req *CaeaSinMovRequest) (*CaeaSinMovResult, error) {
	if !isDigits(req.CAEA, 14) {
		return nil, fmt.Errorf("caea inválido %q", req.CAEA)
	}
	if req.PtoVta <= 0 {
		return nil, fmt.Errorf("ptoVta inválido %d", req.PtoVta)
	}

	resp, err := s.serviceSoap.FECAEASinMovimientoInformar(&FECAEASinMovimientoInformar{
		Auth:   s.getAuth(req.Cuit),
		PtoVta: req.PtoVta,
		CAEA:   req.CAEA,
	})
	if err != nil {
		return nil, soapError(err)
	}

	result := resp.FECAEASinMovimientoInformarResult
	if result == nil {
		return nil, fmt.Errorf("respuesta vacía de FECAEASinMovimientoInformar")
	}

	res := &CaeaSinMovResult{
		CAEA:      req.CAEA,
		PtoVta:    req.PtoVta,
		Resultado: result.Resultado,
		Eventos:   evtToMensajes(result.Events),
	}
	if result.FECAEASinMov != nil {
		res.FchProceso = result.FECAEASinMov.FchProceso
	}

	if err := errorsToAfipError(result.Errors); err != nil {
		if afipErr, ok := err.(*AfipError); ok && afipErr.Code == CodeSinMovYaInformado {
			res.Resultado = "A"
			res.YaInformado = true
			return res, nil
		}
		return nil, err
	}

	if res.Resultado != "A" {
		return res, fmt.Errorf("CAEA sin movimiento rechazado (resultado %q)", res.Resultado)
	}
	return res, nil
}

// CaeaSinMovimientoConsultar consulta los puntos de venta informados sin movimiento para un CAEA.
// Si PtoVta es 0 se consultan todos. Si no hay registros retorna una lista vacía.
func (s *Service) CaeaSinMovimientoConsultar(req *CaeaSinMovRequest) ([]*FECAEASinMov, error) {
	resp, err := s.serviceSoap.FECAEASinMovimientoConsultar(&FECAEASinMovimientoConsultar{
		Auth:   s.getAuth(req.Cuit),
		CAEA:   req.CAEA,
		PtoVta: req.PtoVta,
	})
	if err != nil {
		return nil, soapError(err)
	}

	result := resp.FECAEASinMovimientoConsultarResult
	if result == nil {
		return nil, fmt.Errorf("respuesta vacía de FECAEASinMovimientoConsultar")
	}
	if err := errorsToAfipError(result.Errors); err != nil {
		if afipErr, ok := err.(*AfipError); ok && afipErr.Code == CodeSinMovNoRegistrado {
			return []*FECAEASinMov{}, nil
		}
		return nil, err
	}
	if result.ResultGet == nil || result.ResultGet.FECAEASinMov == nil {
		return []*FECAEASinMov{}, nil
	}
	return result.ResultGet.FECAEASinMov, nil
}

// ---------------------------------------------------------------------------
// Auxiliares: FECompConsultar / FEParamGetPtosVenta
// ---------------------------------------------------------------------------

// CompConsultarRequest es el request para FECompConsultar.
type CompConsultarRequest struct {
	Cuit     int64 `json:"cuit"`
	PtoVta   int32 `json:"ptoVta"`
	CbteTipo int32 `json:"cbteTipo"`
	CbteNro  int64 `json:"cbteNro"`
}

// CompConsultarResult es un comprobante ya registrado en ARCA (CAE o CAEA).
// Sirve para verificar si un comprobante CAEA ya fue informado cuando no se recibió la respuesta.
type CompConsultarResult struct {
	Resultado       string    `json:"Resultado"`
	CodAutorizacion string    `json:"CodAutorizacion"`
	EmisionTipo     string    `json:"EmisionTipo"` // "CAE" / "CAEA"
	FchVto          string    `json:"FchVto"`
	FchProceso      string    `json:"FchProceso"`
	PtoVta          int32     `json:"PtoVta"`
	CbteTipo        int32     `json:"CbteTipo"`
	CbteDesde       int64     `json:"CbteDesde"`
	CbteHasta       int64     `json:"CbteHasta"`
	CbteFch         string    `json:"CbteFch"`
	DocTipo         int32     `json:"DocTipo"`
	DocNro          int64     `json:"DocNro"`
	ImpTotal        float64   `json:"ImpTotal"`
	Observaciones   []Mensaje `json:"Observaciones"`
}

// CompConsultar consulta un comprobante registrado (FECompConsultar).
// Si el comprobante no existe ARCA devuelve el error 602.
func (s *Service) CompConsultar(req *CompConsultarRequest) (*CompConsultarResult, error) {
	resp, err := s.serviceSoap.FECompConsultar(&FECompConsultar{
		Auth: s.getAuth(req.Cuit),
		FeCompConsReq: &FECompConsultaReq{
			CbteTipo: req.CbteTipo,
			CbteNro:  req.CbteNro,
			PtoVta:   req.PtoVta,
		},
	})
	if err != nil {
		return nil, soapError(err)
	}

	result := resp.FECompConsultarResult
	if result == nil {
		return nil, fmt.Errorf("respuesta vacía de FECompConsultar")
	}
	if err := errorsToAfipError(result.Errors); err != nil {
		return nil, err
	}
	get := result.ResultGet
	if get == nil {
		return nil, &AfipError{Code: CodeSinDatos, Msg: "comprobante inexistente"}
	}

	res := &CompConsultarResult{
		Resultado:       get.Resultado,
		CodAutorizacion: get.CodAutorizacion,
		EmisionTipo:     get.EmisionTipo,
		FchVto:          get.FchVto,
		FchProceso:      get.FchProceso,
		PtoVta:          get.PtoVta,
		CbteTipo:        get.CbteTipo,
		Observaciones:   obsToMensajes(get.Observaciones),
	}
	if get.FECAEDetRequest != nil && get.FECAEDetRequest.FEDetRequest != nil {
		d := get.FECAEDetRequest.FEDetRequest
		res.CbteDesde = d.CbteDesde
		res.CbteHasta = d.CbteHasta
		res.CbteFch = d.CbteFch
		res.DocTipo = d.DocTipo
		res.DocNro = d.DocNro
		res.ImpTotal = d.ImpTotal
	}
	return res, nil
}

// PtosVenta devuelve los puntos de venta habilitados para WS (FEParamGetPtosVenta).
// EmisionTipo indica la modalidad, p.ej. "CAE - ..." o "CAEA - ...". Si no hay PV retorna lista vacía.
func (s *Service) PtosVenta(cuit int64) ([]*PtoVenta, error) {
	resp, err := s.serviceSoap.FEParamGetPtosVenta(&FEParamGetPtosVenta{
		Auth: s.getAuth(cuit),
	})
	if err != nil {
		return nil, soapError(err)
	}

	result := resp.FEParamGetPtosVentaResult
	if result == nil {
		return nil, fmt.Errorf("respuesta vacía de FEParamGetPtosVenta")
	}
	if err := errorsToAfipError(result.Errors); err != nil {
		if afipErr, ok := err.(*AfipError); ok && afipErr.Code == CodeSinDatos {
			return []*PtoVenta{}, nil
		}
		return nil, err
	}
	if result.ResultGet == nil || result.ResultGet.PtoVenta == nil {
		return []*PtoVenta{}, nil
	}
	return result.ResultGet.PtoVenta, nil
}
