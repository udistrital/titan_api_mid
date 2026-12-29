package controllers

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/astaxie/beego/logs"

	"github.com/astaxie/beego"
	"github.com/udistrital/titan_api_mid/golog"
	"github.com/udistrital/titan_api_mid/models"
	"github.com/udistrital/utils_oas/request"
)

// PreliquidacionctController operations for Preliquidacionct
type PreliquidacionctController struct {
	beego.Controller
}

func liquidarCPS(ctx context.Context, contrato models.Contrato, diasFebrero *int) (mensaje string, err error) {

	var mesIterativo int //mes para iterar en el ciclo para liquidar todos los meses de una vez
	var anoIterativo int
	var predicados []models.Predicado //variable para inyectar reglas
	var preliquidacion []models.Preliquidacion
	var contratoPreliquidacion models.ContratoPreliquidacion
	var detallePreliquidacion models.DetallePreliquidacion
	var diasALiquidar string
	var aux map[string]interface{}
	var auxDetalle []models.DetallePreliquidacion
	var reglasAlivios string
	var reglasNuevas string //reglas a usar en cada iteracion
	var diasContrato float64
	var emergencia int //Varibale para evitar loop infinito
	cedula, err := strconv.ParseInt(contrato.Documento, 0, 64)
	if err == nil {
		reglasAlivios, contratoPreliquidacion, err = CargarDatosRetefuente(ctx, int(cedula))
	}

	if contrato.FechaInicio.Day() == 31 {
		contrato.FechaInicio = contrato.FechaInicio.Add(24 * time.Hour)
		contrato.FechaFin = contrato.FechaFin.Add(24 * time.Hour)
	}

	// Validación de días de febrero (sobre la FechaFin ya ajustada).
	// Solo aplica cuando el contrato termina en febrero; el valor debe coincidir con
	// el día de FechaFin o completar el mes contable: día de fin < valor <= 30.
	if diasFebrero != nil {
		if contrato.FechaFin.Month() != time.February {
			return "El parámetro de días solo aplica cuando el contrato termina en febrero", fmt.Errorf("días recibidos pero FechaFin no es febrero")
		}
		diaFin := contrato.FechaFin.Day()
		if !(*diasFebrero == diaFin || *diasFebrero == 29 || *diasFebrero == 30) {
			return "El parámetro de días debe ser igual al día de la fecha fin, o 29 o 30", fmt.Errorf("días inválidos: %d para FechaFin día %d", *diasFebrero, diaFin)
		}
	}

	if err == nil {
		mesIterativo = int(contrato.FechaInicio.Month())
		anoIterativo = contrato.FechaInicio.Year()

		diasContrato, _ = CalcularDias(contrato.FechaInicio, contrato.FechaFin)
		diasContrato = diasContrato + 1 //dia inclusive
		// Corrección de la duración total cuando el mes final es febrero:
		// se suma la diferencia entre los días del parámetro y el día real de FechaFin,
		// para que el divisor (tarifa diaria) refleje los días efectivamente liquidados.
		if diasFebrero != nil && contrato.FechaFin.Month() == time.February {
			diasContrato = diasContrato + float64(*diasFebrero-contrato.FechaFin.Day())
		}

		predicados = append(predicados, models.Predicado{Nombre: "valor_contrato(" + contrato.Documento + "," + fmt.Sprintf("%f", contrato.ValorContrato) + "). "})
		predicados = append(predicados, models.Predicado{Nombre: "duracion_contrato(" + contrato.Documento + "," + fmt.Sprintf("%f", diasContrato) + "," + strconv.Itoa(contrato.Vigencia) + "). "})
		reglasbase := cargarReglasBase(ctx, "CT") + reglasAlivios + FormatoReglas(predicados)
		emergencia = 0
		for {
			reglasNuevas = ""
			query := "Ano:" + strconv.Itoa(anoIterativo) + ",Mes:" + strconv.Itoa(mesIterativo) + ",Nominaid:414"
			if _, err := request.GetWithContext(ctx, beego.AppConfig.String("UrlTitanCrud")+"/preliquidacion?limit=-1&query="+query, &aux); err == nil {
				LimpiezaRespuestaRefactor(aux, &preliquidacion)
				if preliquidacion[0].Id == 0 {
					preliquidacion[0] = registrarPreliquidacion(ctx, anoIterativo, mesIterativo, 476, 414)
					contratoPreliquidacion = registrarContratoPreliquidacion(ctx, preliquidacion[0].Id, contrato.Id, contratoPreliquidacion)
				} else {
					contratoPreliquidacion = registrarContratoPreliquidacion(ctx, preliquidacion[0].Id, contrato.Id, contratoPreliquidacion)
				}

				detallePreliquidacion.ContratoPreliquidacionId = &contratoPreliquidacion
				detallePreliquidacion.TipoPreliquidacionId = 397
				detallePreliquidacion.Activo = true
				detallePreliquidacion.EstadoDisponibilidadId = 426
				diasALiquidar, detallePreliquidacion.DiasEspecificos = CalcularPeriodoLiquidacionConDiasFebrero(preliquidacion[0].Ano, preliquidacion[0].Mes, contrato.FechaInicio, contrato.FechaFin, diasFebrero)
				detallePreliquidacion.DiasLiquidados, _ = strconv.ParseFloat(diasALiquidar, 64)
				reglasNuevas = reglasNuevas + reglasbase + "dias_liquidados(" + contrato.Documento + "," + diasALiquidar + ")."
				auxDetalle = golog.LiquidarMesCPS(reglasNuevas, contrato.Documento, contrato.Vigencia, detallePreliquidacion)
				for j := 0; j < len(auxDetalle); j++ {
					registrarDetallePreliquidacion(ctx, auxDetalle[j])
				}

				if mesIterativo == int(contrato.FechaFin.Month()) && anoIterativo == contrato.FechaFin.Year() {
					break
				} else {
					if mesIterativo == 12 {
						mesIterativo = 1
						anoIterativo = anoIterativo + 1
					} else {
						mesIterativo = mesIterativo + 1
					}
					emergencia = emergencia + 1
				}
			} else {
				logs.Error("Error al consultar preliquidaciones")
				return "Error al consultar preliquidaciones", err
			}
			preliquidacion[0].Id = 0 //Para evitar errores al obtener la preliquidación del siguiente mes
		}
	} else {
		logs.Error("Error al consultar información en Ágora:", err)
		return "Error al consultar información en Ágora: ", err
	}
	return "", nil
}
