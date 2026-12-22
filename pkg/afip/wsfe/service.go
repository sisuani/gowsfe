package wsfe

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"strconv"
	"time"

	"github.com/hooklift/gowsdl/soap"
)

const RequestTimeout = 60 * time.Second

const (
	FacturaA     = 1
	NotaCreditoA = 3 
	FacturaB     = 6
	NotaCreditoB = 8
	FacturaC     = 11
	NotaCreditoC = 13
)

type CabRequest struct {
	Cuit     int64 `json:"cuit"`
	PtoVta   int32 `json:"ptoVta"`
	CbteTipo int32 `json:"cbteTipo"`
}

type CaeRequest struct {
	DocTipo    int32   `json:"docTipo"`
	DocNro     int64   `json:"docNro"`
	CbteDesde  int64   `json:"cbteDesde"`
	CbteHasta  int64   `json:"cbteHasta"`
	CbteFch    string  `json:"cbteFch"`
	ImpNeto    float64 `json:"impNeto"`
	ImpOpEx    float64 `json:"impOpEx"`
	ImpTotConc float64 `json:"impTotConc"`
	ImpTotal   float64 `json:"impTotal"`
	ImpTrib    float64 `json:"impTrib"`
	ImpIVA     float64 `json:"impIVA"`
	IvasArray  []struct {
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
	CbteTipoRef int32 `json:"cbteTipoRef"`
	CbteNroRef  int64 `json:"cbteNroRef"`
	// Comprobante asociado (opcionales). CbtePtoVtaRef: PV del comprobante asociado; si es 0 se usa el
	// PV de la cabecera. CbteFchRef: fecha (yyyymmdd) del comprobante asociado; si es "" no se informa.
	CbtePtoVtaRef int32  `json:"cbtePtoVtaRef"`
	CbteFchRef    string `json:"cbteFchRef"`
	CanMisMonExt string `json:"canMisMonExt"`
	CondicionIVAReceptorId int32 `json:"condicionIVAReceptorId"`
}

const URLWSAATesting string = "https://wswhomo.afip.gov.ar/wsfev1/service.asmx?wsdl"
const URLWSAAProduction string = "https://servicios1.afip.gov.ar/wsfev1/service.asmx?wsdl"

// Environment es un tipo de dato
type Environment int

// Constantes de environment
const (
	TESTING Environment = iota
	PRODUCTION
)

// Service es la estructura global del paquete
type Service struct {
	environment Environment
	serviceSoap ServiceSoap
	token       string
	sign        string
}

func BankersRounding(f float64) float64 {
    str := fmt.Sprintf("%.3f", f)
    f, _ = strconv.ParseFloat(str, 64)
    return math.Round(f*100) / 100
}

func NewService(environment Environment, token, sign string) *Service {
	var url string
	if environment == PRODUCTION {
		url = URLWSAAProduction
	} else {
		url = URLWSAATesting
	}

	soapClient := soap.NewClient(url, soap.WithTimeout(RequestTimeout), soap.WithRequestTimeout(RequestTimeout))
	serviceSoap := NewServiceSoap(soapClient)

	return &Service{environment: environment, serviceSoap: serviceSoap, token: token, sign: sign}
}

func (s *Service) getAuth(cuit int64) *FEAuthRequest {
	feAuthRequest := FEAuthRequest{
		Token: s.token,
		Sign:  s.sign,
		Cuit:  cuit,
	}
	return &feAuthRequest
}

func isTimeoutError(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return false
}

func (s *Service) GetUltimoComp(cabRequest *CabRequest) (int32, error) {
	return s.GetUltimoCompTimeout(cabRequest, RequestTimeout)
}

// GetUltimoCompTimeout es GetUltimoComp con un timeout propio para esta llamada (el POS lo usa como
// chequeo rápido de conexión antes de facturar, sin esperar los 60 s de RequestTimeout).
// Los errores que devuelve ARCA (p.ej. token vencido) salen como *AfipError, con su código, para
// poder distinguirlos de un error de comunicación.
func (s *Service) GetUltimoCompTimeout(cabRequest *CabRequest, timeout time.Duration) (int32, error) {
	feCompUltimoAutorizado := FECompUltimoAutorizado{
		Auth:     s.getAuth(cabRequest.Cuit),
		PtoVta:   cabRequest.PtoVta,
		CbteTipo: cabRequest.CbteTipo,
	}

	if timeout <= 0 || timeout > RequestTimeout {
		timeout = RequestTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	feCompUltimoAutorizadoResponse, err := s.serviceSoap.FECompUltimoAutorizadoContext(ctx, &feCompUltimoAutorizado)
	if err != nil {
		if isTimeoutError(err) || errors.Is(err, context.DeadlineExceeded) {
			return -1, fmt.Errorf("timeout: el servicio AFIP no respondió en %s", timeout)
		}
		return -1, err
	}

	result := feCompUltimoAutorizadoResponse.FECompUltimoAutorizadoResult
	if err := errorsToAfipError(result.Errors); err != nil {
		return -1, err
	}

	return result.CbteNro, nil
}

func (s *Service) CaeRequest(cabRequest *CabRequest, caeRequest *CaeRequest) (string, string, error) {
	feCAECabRequest := FECAECabRequest{
		FECabRequest: &FECabRequest{
			CantReg:  1,
			PtoVta:   cabRequest.PtoVta,
			CbteTipo: cabRequest.CbteTipo,
		},
	}

	ivas := make([]*AlicIva, 0)
	for _, iva := range caeRequest.IvasArray {
		alicIva := AlicIva{
			Id:      iva.ID,
			BaseImp: BankersRounding(iva.BaseImp),
			Importe: BankersRounding(iva.Importe),
		}
		ivas = append(ivas, &alicIva)
	}

	arrayOfAlicIvas := ArrayOfAlicIva{
		AlicIva: ivas,
	}

	//body request
	feDetRequest := FEDetRequest{
		Concepto:               1,
		DocTipo:                caeRequest.DocTipo,
		DocNro:                 caeRequest.DocNro,
		CbteDesde:              caeRequest.CbteDesde,
		CbteHasta:              caeRequest.CbteHasta,
		CbteFch:                caeRequest.CbteFch,
		ImpTotal:               BankersRounding(caeRequest.ImpTotal),
		ImpTotConc:             BankersRounding(caeRequest.ImpTotConc),
		ImpNeto:                BankersRounding(caeRequest.ImpNeto),
		ImpOpEx:                BankersRounding(caeRequest.ImpOpEx),
		ImpTrib:                BankersRounding(caeRequest.ImpTrib),
		ImpIVA:                 BankersRounding(caeRequest.ImpIVA),
		MonId:                  "PES",
		CanMisMonExt:           "N",  // Si informa MonId = PES, el campo CanMisMonExt no debe informarse.
		CondicionIVAReceptorId: caeRequest.CondicionIVAReceptorId,
		MonCotiz:               1,
		FchVtoPago:             "",
		FchServDesde:           "",
		FchServHasta:           "",
	}

	// Los comprobantes clase C no informan IVA (1443).
	if !esTipoC(cabRequest.CbteTipo) && (caeRequest.ImpIVA > 0 || caeRequest.ImpNeto > 0) {
		feDetRequest.Iva = &arrayOfAlicIvas
	}

	if caeRequest.CbteFchRef != "" && !isDigits(caeRequest.CbteFchRef, 8) {
		return "", "", fmt.Errorf("cbteFchRef inválido %q, formato yyyymmdd (10213)", caeRequest.CbteFchRef)
	}

	if caeRequest.CbteNroRef > 0 && caeRequest.CbteTipoRef > 0 {
		cbtesAsoc := make([]*CbteAsoc, 0)
		// El comprobante asociado puede haberse emitido en otro PV (p.ej. una factura CAEA o de otra terminal).
		ptoVtaRef := caeRequest.CbtePtoVtaRef
		if ptoVtaRef <= 0 {
			ptoVtaRef = cabRequest.PtoVta
		}
		cuit := ""
		if caeRequest.DocNro > 0 {
			docStr := strconv.FormatInt(caeRequest.DocNro, 10)
			if len(docStr) == 11 {
				cuit = docStr
			}
		}
		cbteAsoc := CbteAsoc{
			Tipo:    caeRequest.CbteTipoRef,
			PtoVta:  ptoVtaRef,
			Nro:     caeRequest.CbteNroRef,
			Cuit:    cuit,
			CbteFch: caeRequest.CbteFchRef, // antes se enviaba la fecha de la NC; es opcional, vacío = no se informa
		}
		cbtesAsoc = append(cbtesAsoc, &cbteAsoc)
		arrayOfCbteAsoc := ArrayOfCbteAsoc{
			CbteAsoc: cbtesAsoc,
		}
		feDetRequest.CbtesAsoc = &arrayOfCbteAsoc
	}

	tributos := make([]*Tributo, 0)
	for _, tributo := range caeRequest.TributosArray {
		tributo := Tributo{
			Id:      tributo.ID,
			BaseImp: BankersRounding(tributo.BaseImp),
			Desc:    tributo.Desc,
			Alic:    tributo.Alic,
			Importe: BankersRounding(tributo.Importe),
		}
		tributos = append(tributos, &tributo)
	}

	if len(tributos) > 0 {
		arrayOfTributo := ArrayOfTributo{
			Tributo: tributos,
		}
		feDetRequest.Tributos = &arrayOfTributo
	}

	feCAEDetRequest := FECAEDetRequest{
		&feDetRequest,
	}
	arrayOfFECAEDetRequest := ArrayOfFECAEDetRequest{
		FECAEDetRequest: []*FECAEDetRequest{&feCAEDetRequest},
	}

	feCAERequest := FECAERequest{
		FeCabReq: &feCAECabRequest,
		FeDetReq: &arrayOfFECAEDetRequest,
	}

	// solicitar cae request
	feCaeSolicitar := FECAESolicitar{
		Auth:     s.getAuth(cabRequest.Cuit),
		FeCAEReq: &feCAERequest,
	}

	feCAESolicitarResponse, err := s.serviceSoap.FECAESolicitar(&feCaeSolicitar)
	if err != nil {
		if isTimeoutError(err) {
			return "", "", fmt.Errorf("timeout: el servicio AFIP no respondió en %s", RequestTimeout)
		}
		return "", "", err
	}

	feCAESolicitarResult := feCAESolicitarResponse.FECAESolicitarResult
	if feCAESolicitarResult.Errors != nil {
		return "", "", fmt.Errorf(feCAESolicitarResult.Errors.Err[0].Msg)
	}

	feDetResponse := feCAESolicitarResult.FeDetResp
	cae := feDetResponse.FECAEDetResponse[0].CAE
	caeFchVto := feDetResponse.FECAEDetResponse[0].CAEFchVto

	if len(feDetResponse.FECAEDetResponse) > 0 {
		if feDetResponse.FECAEDetResponse[0].Observaciones != nil {
			return cae, caeFchVto, fmt.Errorf(feDetResponse.FECAEDetResponse[0].Observaciones.Obs[0].Msg)
		}
	}

	return cae, caeFchVto, nil
}
