## linux compile

```sh
go build -o gowsfe.so -buildmode=c-shared cmd/lib/main.go
```

## windows compile
```sh
go build -o gowsfe.dll -buildmode=c-shared cmd/lib/main.go
```

## gowsdl

https://github.com/hooklift/gowsdl

```sh
go get github.com/hooklift/gowsdl/...
```

## WSDL AFIP

```sh
gowsdl -p pkg/afip/wsfe -o wsfep.go https://servicios1.afip.gov.ar/wsfev1/service.asmx?WSDL
```
or
```sh
gowsdl -p pkg/afip/wsfe -o wsfeh.go https://wswhomo.afip.gov.ar/wsfev1/service.asmx?WSDL
```

<b>Note: If this results in malformed code, fall back to the alternative below and rename manually.</b>

```sh
gowsdl https://servicios1.afip.gov.ar/wsfev1/service.asmx?WSDL
```
or
```sh
gowsdl https://wswhomo.afip.gov.ar/wsfev1/service.asmx?WSDL
```

Move the output from the previous step to `pkg/afip/wsfe/wsfe.go`

## Tests

```sh
go test ./pkg/afip/wsfe/
```

## CaeRequest: comprobante asociado (NC/ND)

Además de `cbteTipoRef` y `cbteNroRef`, el detalle acepta `cbtePtoVtaRef` (PV del comprobante
asociado; `0` = PV de la cabecera) y `cbteFchRef` (`yyyymmdd`; vacío = no se informa).

## CAEA

Implementado en `pkg/afip/wsfe/caea.go` según el manual WSFEv1 "RG 4291 – Proyecto FE v4.7"
(ARCA, 01/09/2026). Desde la RG 5782/2025 el CAEA es solo para contingencia y `CbteFchHsGen`
es obligatorio al informar.

Funciones exportadas (JSON in / JSON out; el `char*` devuelto se libera con `free`). Si devuelven
`""` hubo un error: `LastError()` y `LastErrorCode()` (código de ARCA, `-1` = error local).

- `CreateWSFEServiceTesting(certsPath, cuit)`: igual que `CreateWSFEService` pero contra homologación.
- `CaeaSolicitar`, `CaeaConsultar`, `CaeaObtener` (solicita y, si ya existe -15008-, consulta):
  `{"cuit","periodo":yyyymm,"orden":1|2}`.
- `CaeaRegInformativo(cab, det)`: informa un comprobante emitido con CAEA. Devuelve
  `{"Resultado":"A"|"R", ...}` también en caso de rechazo.
- `CaeaSinMovimientoInformar`, `CaeaSinMovimientoConsultar`: `{"cuit","ptoVta","caea"}`.
- `CompConsultar`: `{"cuit","ptoVta","cbteTipo","cbteNro"}`.
- `PtosVenta`: `{"cuit"}`.
- `LastErrorCode()`.
