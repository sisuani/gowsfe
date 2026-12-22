package main

import "C"

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/sisuani/gowsfe/pkg/afip/wsafip"
	"github.com/sisuani/gowsfe/pkg/afip/wsfe"
)

// ErrNoService (LastErrorCode) indica que no hay servicio WSFE: nunca hubo un login exitoso.
const ErrNoService = -2

var lastError string
var lastErrorCode int32
var wsafipService *wsafip.Service
var wsfeService *wsfe.Service

func writeToLog(message string) error {
	file, err := os.OpenFile("gowsfe.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("error al abrir/crear el archivo: %v", err)
	}
	defer file.Close()

	logEntry := fmt.Sprintf("[%s] %s\r\n", time.Now().Format("2006-01-02 15:04:05"), message)

	if _, err := file.WriteString(logEntry); err != nil {
		return fmt.Errorf("error al escribir en el archivo: %v", err)
	}

	return nil
}

//export GetCertExpiryDays
func GetCertExpiryDays(certsPath string) int64 {
	crtPath := certsPath + "/cert.crt"

	writeToLog("GetCertExpiryDays()")

	certData, err := os.ReadFile(crtPath)
	if err != nil {
		writeToLog(fmt.Sprintf("  |_ Error al leer el certificado: %v", err))
		return -1
	}

	block, _ := pem.Decode(certData)
	if block == nil {
		writeToLog("  |_ No se pudo decodificar el certificado PEM")
		return -1
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		writeToLog(fmt.Sprintf("  |_ Error al parsear el certificado: %v", err))
		return -1
	}

	now := time.Now()
	expiry := cert.NotAfter
	daysRemaining := int64(expiry.Sub(now).Hours() / 24)

	if daysRemaining < 0 {
		writeToLog("  |_ El certificado ya ha expirado")
		return 0
	}

	writeToLog(fmt.Sprintf("  |_ Dias para que el certificado expire: %v", daysRemaining))
	return daysRemaining
}

// clearError limpia el último error. Se llama al inicio de cada función exportada.
func clearError() {
	lastError = ""
	lastErrorCode = 0
}

// setError guarda el error y, si es un error de ARCA, su código (ver LastErrorCode).
// Los errores locales (validación, comunicación, parseo) quedan con código -1.
func setError(err error) {
	if err == nil {
		return
	}
	lastError = err.Error()
	if afipErr, ok := err.(*wsfe.AfipError); ok {
		lastErrorCode = afipErr.Code
	} else {
		lastErrorCode = -1
	}
}

// serviceReady evita el panic (y la caída de todo el POS) cuando se llama a ARCA sin un login previo
// exitoso: si el POS arranca sin conexión, CreateWSFEService falla y wsfeService queda nil.
// Retorna false con LastErrorCode() == ErrNoService (-2): hace falta un login antes de reintentar.
func serviceReady(fn string) bool {
	if wsfeService != nil {
		return true
	}
	lastError = "servicio WSFE no inicializado: no hubo login exitoso con WSAA (CreateWSFEService)"
	lastErrorCode = ErrNoService
	writeToLog(fmt.Sprintf("  |_ %s(): %s", fn, lastError))
	return false
}

// toCJSON serializa v a JSON. En caso de error retorna "" y setea lastError.
func toCJSON(v interface{}) *C.char {
	js, err := json.Marshal(v)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error serializando respuesta: %s", lastError))
		return C.CString("")
	}
	writeToLog(fmt.Sprintf("[CAEA]   |_ response: %s", js))
	return C.CString(string(js))
}

func createService(env wsafip.Environment, wsfeEnv wsfe.Environment, certsPath string) bool {
	return createServiceRetry(env, wsfeEnv, certsPath, true)
}

// createServiceRetry hace el login con WSAA. Con retry, si falla espera 10 s y reintenta una vez
// (comportamiento histórico de CreateWSFEService).
func createServiceRetry(env wsafip.Environment, wsfeEnv wsfe.Environment, certsPath string, retry bool) bool {
	clearError()
	crt := certsPath + "/" + "cert.crt"
	key := certsPath + "/" + "cert.key"

	writeToLog(fmt.Sprintf("CreateWSFEService() env: %v", env))
	writeToLog(fmt.Sprintf("  |_ crt: %s", crt))
	writeToLog(fmt.Sprintf("  |_ key: %s", key))

	wsafipService = wsafip.NewService(env, crt, key)
	var err error
	token, sign, _, err := wsafipService.GetLoginTicket("wsfe")
	if err != nil {
		writeToLog(fmt.Sprintf("  |_ Error al obtener el login ticket: %v", err))
		setError(err)
		if !retry {
			return false
		}

		// reintentar una vez después de 10 segundos antes de devolver el error
		time.Sleep(10 * time.Second)
		token, sign, _, err = wsafipService.GetLoginTicket("wsfe")
		if err != nil {
			writeToLog(fmt.Sprintf("  |_ Reintento fallido al obtener el login ticket: %v", err))
			setError(err)
			return false
		}
		clearError() // el reintento funcionó
	}

	if token == "" || sign == "" {
		writeToLog("  |_ Token o Sign vacíos después de obtener el login ticket")
		lastError = "token o sign vacíos"
		lastErrorCode = -1
		return false
	}

	wsfeService = wsfe.NewService(wsfeEnv, token, sign)
	return true
}

// CreateWSFEService crea el servicio contra PRODUCCIÓN.

//export CreateWSFEService
func CreateWSFEService(certsPath string, cuit int64) bool {
	return createService(wsafip.PRODUCTION, wsfe.PRODUCTION, certsPath)
}

// CreateWSFEServiceTimeout crea el servicio contra PRODUCCIÓN con un solo intento de login y el
// timeout indicado (segundos; <= 0 usa el de siempre, 60 s). Sin el reintento con espera de 10 s de
// CreateWSFEService: los reintentos los maneja el POS, sin bloquear la librería mientras espera.

//export CreateWSFEServiceTimeout
func CreateWSFEServiceTimeout(certsPath string, cuit int64, timeoutSeconds int32) bool {
	previous := wsafip.RequestTimeout
	if timeoutSeconds > 0 {
		wsafip.RequestTimeout = time.Duration(timeoutSeconds) * time.Second
	}
	defer func() { wsafip.RequestTimeout = previous }()
	writeToLog(fmt.Sprintf("CreateWSFEServiceTimeout() timeout: %v, sin reintento", wsafip.RequestTimeout))
	return createServiceRetry(wsafip.PRODUCTION, wsfe.PRODUCTION, certsPath, false)
}

// CreateWSFEServiceTesting crea el servicio contra HOMOLOGACIÓN (requiere certificado de homologación).

//export CreateWSFEServiceTesting
func CreateWSFEServiceTesting(certsPath string, cuit int64) bool {
	return createService(wsafip.TESTING, wsfe.TESTING, certsPath)
}

//export GetUltimoComp
func GetUltimoComp(requestStrCchar *C.char) int64 {
	writeToLog("GetUltimoComp() antes de parsear el request")
	clearError()
	requestStr := C.GoString(requestStrCchar)
	writeToLog("GetUltimoComp() despues de parsear el request")

	writeToLog("GetUltimoComp()")
	writeToLog(fmt.Sprintf("  |_ Request: %s", requestStr))

	cabRequest := wsfe.CabRequest{}
	if err := json.Unmarshal([]byte(requestStr), &cabRequest); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("  |_ Error al parsear el request: %s", lastError))
		return -1
	}
	if !serviceReady("GetUltimoComp") {
		return -1
	}
	cbteNro, err := wsfeService.GetUltimoComp(&cabRequest)
	writeToLog(fmt.Sprintf("  |_ Ultimo Comprobante (AFIP): %d", cbteNro))
	if err != nil {
		setError(err)
		cbteNro = -1
	}
	writeToLog(fmt.Sprintf("  |_ Ultimo Comprobante: %d", cbteNro))
	return int64(cbteNro)
}

// GetUltimoCompTimeout es GetUltimoComp con timeout propio (segundos). Sirve como chequeo rápido de
// conexión. Si falla retorna -1 y LastErrorCode() indica el motivo:
//   > 0  ARCA respondió con un error (p.ej. token vencido): la conexión anda, hace falta un login.
//   -1   error de comunicación o timeout.
//   -2   no hubo login (ErrNoService).

//export GetUltimoCompTimeout
func GetUltimoCompTimeout(requestStrCchar *C.char, timeoutSeconds int32) int64 {
	clearError()
	requestStr := C.GoString(requestStrCchar)
	writeToLog("GetUltimoCompTimeout()")
	writeToLog(fmt.Sprintf("  |_ Request: %s timeout: %ds", requestStr, timeoutSeconds))

	cabRequest := wsfe.CabRequest{}
	if err := json.Unmarshal([]byte(requestStr), &cabRequest); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("  |_ Error al parsear el request: %s", lastError))
		return -1
	}
	if !serviceReady("GetUltimoCompTimeout") {
		return -1
	}
	cbteNro, err := wsfeService.GetUltimoCompTimeout(&cabRequest, time.Duration(timeoutSeconds)*time.Second)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("  |_ error (code %d): %s", lastErrorCode, lastError))
		return -1
	}
	writeToLog(fmt.Sprintf("  |_ Ultimo Comprobante: %d", cbteNro))
	return int64(cbteNro)
}

//export CaeRequest
func CaeRequest(cabRequestCchar, detRequestCchar *C.char) (*C.char, *C.char) {
	clearError()
	cabRequestStr := C.GoString(cabRequestCchar)
	detRequestStr := C.GoString(detRequestCchar)

	writeToLog("CaeRequest()")
	writeToLog(fmt.Sprintf("  |_ CAB: %s", cabRequestStr))
	writeToLog(fmt.Sprintf("  |_ DET: %s", detRequestStr))

	cabRequest := wsfe.CabRequest{}
	err := json.Unmarshal([]byte(cabRequestStr), &cabRequest)
	if err != nil {
		setError(err)
		return C.CString(""), C.CString("")
	}

	caeRequest := wsfe.CaeRequest{}
	err = json.Unmarshal([]byte(detRequestStr), &caeRequest)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("  |_ error: %s", lastError))
		return C.CString(""), C.CString("")
	}

	if !serviceReady("CaeRequest") {
		return C.CString(""), C.CString("")
	}
	cae, caeFchVto, err := wsfeService.CaeRequest(&cabRequest, &caeRequest)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("  |_ error: %s", lastError))
	}

	writeToLog(fmt.Sprintf("  |_ cae: %s", cae))
	writeToLog(fmt.Sprintf("  |_ vto: %s", caeFchVto))
	return C.CString(cae), C.CString(caeFchVto)
}

// ---------------------------------------------------------------------------
// CAEA
//
// Convención: todas las funciones reciben un JSON y devuelven un JSON (char* que el
// llamador debe liberar con free). Si devuelven "" hubo un error: ver LastError() y
// LastErrorCode() (código de ARCA, o -1 si es un error local / de comunicación).
// ---------------------------------------------------------------------------

// CaeaSolicitar solicita un CAEA (FECAEASolicitar).
// Request:  {"cuit":..., "periodo":yyyymm, "orden":1|2}
// Response: {"CAEA","Periodo","Orden","FchVigDesde","FchVigHasta","FchTopeInf","FchProceso",
//            "Observaciones":[{"Code","Msg"}],"Eventos":[...],"Existente":false}
// Si el CAEA ya fue otorgado retorna "" con LastErrorCode() == 15008 (ver CaeaObtener).

//export CaeaSolicitar
func CaeaSolicitar(reqCchar *C.char) *C.char {
	clearError()
	writeToLog("[CAEA] CaeaSolicitar()")
	writeToLog(fmt.Sprintf("[CAEA]   |_ request: %s", C.GoString(reqCchar)))
	req := wsfe.CaeaRequest{}
	if err := json.Unmarshal([]byte(C.GoString(reqCchar)), &req); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	if !serviceReady("CaeaSolicitar") {
		return C.CString("")
	}
	res, err := wsfeService.CaeaSolicitar(&req)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}
	return toCJSON(res)
}

// CaeaConsultar consulta un CAEA ya otorgado (FECAEAConsultar). Mismo request/response que CaeaSolicitar.

//export CaeaConsultar
func CaeaConsultar(reqCchar *C.char) *C.char {
	clearError()
	writeToLog("[CAEA] CaeaConsultar()")
	writeToLog(fmt.Sprintf("[CAEA]   |_ request: %s", C.GoString(reqCchar)))
	req := wsfe.CaeaRequest{}
	if err := json.Unmarshal([]byte(C.GoString(reqCchar)), &req); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	if !serviceReady("CaeaConsultar") {
		return C.CString("")
	}
	res, err := wsfeService.CaeaConsultar(&req)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}
	return toCJSON(res)
}

// CaeaObtener solicita el CAEA y si ya estaba otorgado (15008) lo consulta.
// Mismo request/response que CaeaSolicitar; "Existente" indica si se recuperó por consulta.

//export CaeaObtener
func CaeaObtener(reqCchar *C.char) *C.char {
	clearError()
	writeToLog("[CAEA] CaeaObtener()")
	writeToLog(fmt.Sprintf("[CAEA]   |_ request: %s", C.GoString(reqCchar)))
	req := wsfe.CaeaRequest{}
	if err := json.Unmarshal([]byte(C.GoString(reqCchar)), &req); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	if !serviceReady("CaeaObtener") {
		return C.CString("")
	}
	res, err := wsfeService.CaeaObtener(&req)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}
	return toCJSON(res)
}

// CaeaRegInformativo informa un comprobante emitido con CAEA (FECAEARegInformativo).
// cab: {"cuit":..., "ptoVta":<PV CAEA>, "cbteTipo":...}
// det: igual que CaeRequest + "caea", "cbteFchHsGen" (yyyymmddhhmiss, obligatorio),
//      "concepto", "cbtePtoVtaRef", "cbteFchRef", "actividades":[...]
// Response: {"Resultado":"A"|"R","CAEA","PtoVta","CbteTipo","CbteDesde","CbteHasta","CbteFch",
//            "FchProceso","Reproceso","Observaciones":[...],"Errores":[...],"Eventos":[...]}
// Retorna JSON siempre que ARCA haya respondido, aunque sea un rechazo ("R"); en ese caso
// LastError() contiene el detalle. Retorna "" si el request es inválido o falló la comunicación.

//export CaeaRegInformativo
func CaeaRegInformativo(cabRequestCchar, detRequestCchar *C.char) *C.char {
	clearError()
	writeToLog("[CAEA] CaeaRegInformativo()")
	writeToLog(fmt.Sprintf("[CAEA]   |_ CAB: %s", C.GoString(cabRequestCchar)))
	writeToLog(fmt.Sprintf("[CAEA]   |_ DET: %s", C.GoString(detRequestCchar)))

	cabRequest := wsfe.CabRequest{}
	if err := json.Unmarshal([]byte(C.GoString(cabRequestCchar)), &cabRequest); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	caeaReq := wsfe.CaeaRegRequest{}
	if err := json.Unmarshal([]byte(C.GoString(detRequestCchar)), &caeaReq); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	if !serviceReady("CaeaRegInformativo") {
		return C.CString("")
	}
	res, err := wsfeService.CaeaRegInformativo(&cabRequest, &caeaReq)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	writeToLog(fmt.Sprintf("[CAEA]   |_ Resultado: %q (Errores: %d, Observaciones: %d, Eventos: %d)",
		res.Resultado, len(res.Errores), len(res.Observaciones), len(res.Eventos)))
	if res.Resultado != "A" {
		msgs := append(append([]wsfe.Mensaje{}, res.Errores...), res.Observaciones...)
		if len(msgs) > 0 {
			setError(&wsfe.AfipError{Code: msgs[0].Code, Msg: msgs[0].Msg})
		} else {
			lastError = "comprobante CAEA rechazado"
			lastErrorCode = -1
		}
		writeToLog(fmt.Sprintf("[CAEA]   |_ rechazado (code %d): %s", lastErrorCode, lastError))
	}
	return toCJSON(res)
}

// CaeaSinMovimientoInformar informa un punto de venta sin movimientos para un CAEA.
// Request:  {"cuit":..., "ptoVta":..., "caea":...}
// Response: {"CAEA","PtoVta","FchProceso","Resultado":"A","YaInformado":bool,"Eventos":[...]}
// Si el PV ya había sido informado (1209) retorna Resultado "A" y YaInformado true.

//export CaeaSinMovimientoInformar
func CaeaSinMovimientoInformar(reqCchar *C.char) *C.char {
	clearError()
	writeToLog("[CAEA] CaeaSinMovimientoInformar()")
	writeToLog(fmt.Sprintf("[CAEA]   |_ request: %s", C.GoString(reqCchar)))
	req := wsfe.CaeaSinMovRequest{}
	if err := json.Unmarshal([]byte(C.GoString(reqCchar)), &req); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	if !serviceReady("CaeaSinMovimientoInformar") {
		return C.CString("")
	}
	res, err := wsfeService.CaeaSinMovimientoInformar(&req)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}
	return toCJSON(res)
}

// CaeaSinMovimientoConsultar consulta los puntos de venta informados sin movimientos para un CAEA.
// Request:  {"cuit":..., "caea":..., "ptoVta":<0 = todos>}
// Response: [{"CAEA","PtoVta","FchProceso"}, ...] (lista vacía si no hay)

//export CaeaSinMovimientoConsultar
func CaeaSinMovimientoConsultar(reqCchar *C.char) *C.char {
	clearError()
	writeToLog("[CAEA] CaeaSinMovimientoConsultar()")
	writeToLog(fmt.Sprintf("[CAEA]   |_ request: %s", C.GoString(reqCchar)))
	req := wsfe.CaeaSinMovRequest{}
	if err := json.Unmarshal([]byte(C.GoString(reqCchar)), &req); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	if !serviceReady("CaeaSinMovimientoConsultar") {
		return C.CString("")
	}
	lista, err := wsfeService.CaeaSinMovimientoConsultar(&req)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}
	return toCJSON(lista)
}

// CompConsultar consulta un comprobante registrado en ARCA (FECompConsultar).
// Útil para saber si un comprobante CAEA ya fue informado cuando se perdió la respuesta.
// Request:  {"cuit":..., "ptoVta":..., "cbteTipo":..., "cbteNro":...}
// Response: {"Resultado","CodAutorizacion","EmisionTipo","FchVto","FchProceso","PtoVta","CbteTipo",
//            "CbteDesde","CbteHasta","CbteFch","DocTipo","DocNro","ImpTotal","Observaciones":[...]}
// Si el comprobante no existe retorna "" con LastErrorCode() == 602.

//export CompConsultar
func CompConsultar(reqCchar *C.char) *C.char {
	clearError()
	writeToLog("[CAEA] CompConsultar()")
	writeToLog(fmt.Sprintf("[CAEA]   |_ request: %s", C.GoString(reqCchar)))
	req := wsfe.CompConsultarRequest{}
	if err := json.Unmarshal([]byte(C.GoString(reqCchar)), &req); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	if !serviceReady("CompConsultar") {
		return C.CString("")
	}
	res, err := wsfeService.CompConsultar(&req)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}
	return toCJSON(res)
}

// PtosVenta devuelve los puntos de venta habilitados para WS (FEParamGetPtosVenta).
// Request:  {"cuit":...}
// Response: [{"Nro","EmisionTipo","Bloqueado","FchBaja"}, ...]

//export PtosVenta
func PtosVenta(reqCchar *C.char) *C.char {
	clearError()
	writeToLog("[CAEA] PtosVenta()")
	writeToLog(fmt.Sprintf("[CAEA]   |_ request: %s", C.GoString(reqCchar)))
	req := struct {
		Cuit int64 `json:"cuit"`
	}{}
	if err := json.Unmarshal([]byte(C.GoString(reqCchar)), &req); err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}

	if !serviceReady("PtosVenta") {
		return C.CString("")
	}
	lista, err := wsfeService.PtosVenta(req.Cuit)
	if err != nil {
		setError(err)
		writeToLog(fmt.Sprintf("[CAEA]   |_ error (code %d): %s", lastErrorCode, lastError))
		return C.CString("")
	}
	return toCJSON(lista)
}

//export LastError
func LastError() *C.char {
	return C.CString(lastError)
}

// LastErrorCode devuelve el código de ARCA del último error (0 = sin error, -1 = error local).

//export LastErrorCode
func LastErrorCode() int32 {
	return lastErrorCode
}

func main() {
	ret := CreateWSFEService("certs", 20285142084)
	if !ret {
		log.Println(lastError)
		return
	}

	request := C.CString(`{"cbteTipo":1,"cuit":20285142084,"pos":6}`)
	nroUltimoComp := GetUltimoComp(request)
	log.Println(nroUltimoComp)

	/*
		pos := int32(6)

		nroUltimoComp := GetUltimoComp(20285142084, pos, CBTE_TIPO_CN_A)
		log.Println(nroUltimoComp)

		for i := 1; i < 100; i++ {
			nroUltimoComp := GetUltimoComp(20285142084, pos, CBTE_TIPO_CN_A)
			today := time.Now().Format("20060102")

			ivasMap := make(map[string]float64)
			ivasMap["210"] = 0.21
			cae, caeFchVto := CaeRequest(20285142084, pos, CBTE_TIPO_CN_A, 80, 20277342562, nroUltimoComp+1, nroUltimoComp+1, today, 2.21, 0, 1, 0, 1, 0.21, ivasMap, CBTE_TIPO_INV_A, 36)

			log.Println(nroUltimoComp, cae, caeFchVto, lastError)

			time.Sleep(time.Minute * 60)
		}
	*/
}
