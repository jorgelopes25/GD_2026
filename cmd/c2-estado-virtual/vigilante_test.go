package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

func TestClassificar(t *testing.T) {
	desat := 90 * time.Second
	indisp := 300 * time.Second

	tests := []struct {
		nome     string
		agora    time.Time
		ultimo   time.Time
		esperado mensagens.SyncStatus
	}{
		{
			nome:     "evento recente - sincronizado",
			agora:    time.Unix(100, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincSincronizado,
		},
		{
			nome:     "evento há 50s - sincronizado",
			agora:    time.Unix(150, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincSincronizado,
		},
		{
			nome:     "evento há 95s - desatualizado",
			agora:    time.Unix(195, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincDesatualizado,
		},
		{
			nome:     "evento há 290s - desatualizado",
			agora:    time.Unix(390, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincDesatualizado,
		},
		{
			nome:     "evento há 305s - indisponível",
			agora:    time.Unix(405, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincIndisponivel,
		},
		{
			nome:     "evento há 1000s - indisponível",
			agora:    time.Unix(1100, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincIndisponivel,
		},
	}

	for _, tt := range tests {
		t.Run(tt.nome, func(t *testing.T) {
			resultado := Classificar(tt.agora, tt.ultimo, desat, indisp)
			if resultado != tt.esperado {
				t.Errorf("Classificar() = %v, esperado %v", resultado, tt.esperado)
			}
		})
	}
}

// ambienteVigilante: aplicador e vigilante sobre um C9 falso, com um relógio falso que começa em t0.
type ambienteVigilante struct {
	a   *Aplicador
	v   *Vigilante
	c9  *c9Falso
	pub *produtorFalso
	rel *relogio.Falso
	top *Topologia
	t0  time.Time
	n   int
}

func novoAmbienteVigilante(t *testing.T, c9 *c9Falso, t0 time.Time, limiares string) *ambienteVigilante {
	t.Helper()
	lim, err := LerLimiares(limiares)
	if err != nil {
		t.Fatal(err)
	}
	amb := &ambienteVigilante{c9: c9, pub: &produtorFalso{}, rel: relogio.NovoFalso(t0), top: topologiaTeste(t, 60), t0: t0}
	reg := metricas.Novo()
	amb.a = NovoAplicador(c9, amb.pub, amb.top, amb.rel, slog.New(slog.NewTextHandler(io.Discard, nil)), reg)
	amb.v = NovoVigilante(amb.a, lim, 10*time.Second, reg)
	if err := amb.a.Arrancar(context.Background()); err != nil {
		t.Fatalf("arrancar: %v", err)
	}
	return amb
}

// evento aplica um evento com o carimbo do instante atual do relógio falso.
func (amb *ambienteVigilante) evento(t *testing.T, fonte, espaco string, tipo mensagens.TipoEvento) {
	t.Helper()
	amb.n++
	agora := amb.rel.Agora()
	ev := mensagens.EventoValidado{EventoFisico: mensagens.EventoFisico{EventoID: fonte + "-" + agora.Format("150405.000"),
		FonteID: fonte, EspacoID: espaco, TipoEvento: tipo, Timestamp: agora}, RecebidoEm: agora, ValidadoEm: agora}
	if err := amb.a.Aplicar(context.Background(), ev, mensagens.TopicoEventosValidados, 0, int64(amb.n)); err != nil {
		t.Fatalf("aplicar: %v", err)
	}
}

// ate avança o relógio até t0+d e faz uma volta de vigilância.
func (amb *ambienteVigilante) ate(t *testing.T, d time.Duration) {
	t.Helper()
	amb.rel.Avancar(amb.t0.Add(d).Sub(amb.rel.Agora()))
	if err := amb.v.Verificar(context.Background()); err != nil {
		t.Fatalf("verificar aos %s: %v", d, err)
	}
}

func anomaliasDe(pubs []publicacao, fonte string, motivo mensagens.MotivoAnomalia) int {
	n := 0
	for _, a := range anomaliasPublicadas(pubs) {
		if a.Motivo == motivo && a.FonteID != nil && *a.FonteID == fonte {
			n++
		}
	}
	return n
}

func (c *c9Falso) syncDe(fonte, espaco string) mensagens.SyncStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sinc[fonte+"|"+espaco].SyncStatus
}

var t0Vigilante = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

// O teste da especificação: fonte sem eventos 95 s → DESATUALIZADO (1 publicação); 305 s → INDISPONIVEL
// (+1 publicação, +1 anomalia); um evento volta → SINCRONIZADO; o estado do espaço nunca muda.
func TestVigilanteFonteCaladaDesatualizaEDepoisFicaIndisponivel(t *testing.T) {
	amb := novoAmbienteVigilante(t, novoC9Falso(), t0Vigilante, "SENSOR_VAGA=90s/300s")
	amb.evento(t, "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao)
	inicio := amb.pub.total()

	amb.ate(t, 85*time.Second)
	if e := estadosPublicados(amb.pub.desde(inicio), "CAIS03"); len(e) != 0 {
		t.Fatalf("aos 85 s não devia haver publicações do CAIS03: %+v", e)
	}

	amb.ate(t, 95*time.Second)
	e := estadosPublicados(amb.pub.desde(inicio), "CAIS03")
	if len(e) != 1 || e[0].SyncStatus != mensagens.SincDesatualizado || e[0].Estado != mensagens.EspacoOcupado {
		t.Fatalf("aos 95 s: esperada 1 publicação OCUPADO/DESATUALIZADO, obtive %+v", e)
	}
	if s := amb.c9.syncDe("SENSOR-CAIS03", "CAIS03"); s != mensagens.SincDesatualizado {
		t.Fatalf("C9 aos 95 s: %s", s)
	}

	amb.ate(t, 200*time.Second) // nada de novo entre os limiares
	amb.ate(t, 305*time.Second)
	pubs := amb.pub.desde(inicio)
	e = estadosPublicados(pubs, "CAIS03")
	if len(e) != 2 || e[1].SyncStatus != mensagens.SincIndisponivel || e[1].Estado != mensagens.EspacoOcupado {
		t.Fatalf("aos 305 s: esperadas 2 publicações, a última OCUPADO/INDISPONIVEL; obtive %+v", e)
	}
	if n := anomaliasDe(pubs, "SENSOR-CAIS03", mensagens.MotivoFonteIndisponivel); n != 1 {
		t.Fatalf("anomalias FONTE_INDISPONIVEL aos 305 s = %d; esperada 1", n)
	}
	if s := amb.c9.syncDe("SENSOR-CAIS03", "CAIS03"); s != mensagens.SincIndisponivel {
		t.Fatalf("C9 aos 305 s: %s", s)
	}

	// Uma por episódio: as voltas seguintes não repetem nada.
	amb.ate(t, 900*time.Second)
	pubs = amb.pub.desde(inicio)
	if len(estadosPublicados(pubs, "CAIS03")) != 2 || anomaliasDe(pubs, "SENSOR-CAIS03", mensagens.MotivoFonteIndisponivel) != 1 {
		t.Fatalf("o vigilante repetiu publicações depois de INDISPONIVEL: %+v", estadosPublicados(pubs, "CAIS03"))
	}

	// O heartbeat volta: SINCRONIZADO, o mesmo estado.
	amb.evento(t, "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao)
	e = estadosPublicados(amb.pub.desde(inicio), "CAIS03")
	if len(e) != 3 || e[2].SyncStatus != mensagens.SincSincronizado || e[2].Estado != mensagens.EspacoOcupado {
		t.Fatalf("depois do evento: esperada a 3.ª publicação OCUPADO/SINCRONIZADO; obtive %+v", e)
	}
	if s := amb.c9.syncDe("SENSOR-CAIS03", "CAIS03"); s != mensagens.SincSincronizado {
		t.Fatalf("C9 depois do evento: %s", s)
	}

	// Novo episódio: nova anomalia.
	amb.ate(t, 900*time.Second+305*time.Second)
	if n := anomaliasDe(amb.pub.desde(inicio), "SENSOR-CAIS03", mensagens.MotivoFonteIndisponivel); n != 2 {
		t.Fatalf("anomalias depois do segundo episódio = %d; esperadas 2", n)
	}
}

// Uma fonte da topologia que nunca enviou nada tem o prazo completo a contar do arranque.
func TestVigilanteFonteSemRegistoTemPrazoDesdeOArranque(t *testing.T) {
	amb := novoAmbienteVigilante(t, novoC9Falso(), t0Vigilante, "SENSOR_VAGA=90s/300s")
	if e := estadosPublicados(amb.pub.desde(0), "CAIS01"); len(e) != 1 || e[0].SyncStatus != mensagens.SincSincronizado {
		t.Fatalf("no arranque o CAIS01 (sensor sem registo) devia sair SINCRONIZADO: %+v", e)
	}
	inicio := amb.pub.total()
	amb.ate(t, 89*time.Second)
	if e := estadosPublicados(amb.pub.desde(inicio), "CAIS01"); len(e) != 0 {
		t.Fatalf("aos 89 s: %+v", e)
	}
	amb.ate(t, 90*time.Second)
	if e := estadosPublicados(amb.pub.desde(inicio), "CAIS01"); len(e) != 1 || e[0].SyncStatus != mensagens.SincDesatualizado ||
		e[0].Estado != mensagens.EspacoDesconhecido {
		t.Fatalf("aos 90 s: esperado DESCONHECIDO/DESATUALIZADO, obtive %+v", e)
	}
	if s := amb.c9.syncDe("SENSOR-CAIS01", "CAIS01"); s != mensagens.SincDesatualizado {
		t.Fatalf("C9: %s", s)
	}
}

// Tipos sem limiares (CANCELA) não são vigiados, nem fontes inativas.
func TestVigilanteIgnoraTiposSemLimiaresEFontesInativas(t *testing.T) {
	amb := novoAmbienteVigilante(t, novoC9Falso(), t0Vigilante, "SENSOR_VAGA=90s/300s")
	amb.evento(t, "CANCELA-N", "ACESSO-N", mensagens.EventoEntrada)
	b, _ := json.Marshal(mensagens.Fonte{FonteID: "SENSOR-CAIS05", TipoFonte: mensagens.FonteSensorVaga, EspacoID: "CAIS05", Ativa: false})
	if _, err := amb.top.Aplicar(mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoFonte, ID: "SENSOR-CAIS05", Versao: 2, Dados: b}); err != nil {
		t.Fatal(err)
	}
	inicio := amb.pub.total()
	amb.ate(t, time.Hour)
	pubs := amb.pub.desde(inicio)
	if e := estadosPublicados(pubs, "ACESSO-N"); len(e) != 0 {
		t.Fatalf("a cancela não devia ser vigiada: %+v", e)
	}
	if e := estadosPublicados(pubs, "CAIS05"); len(e) != 0 {
		t.Fatalf("a fonte inativa não devia ser vigiada: %+v", e)
	}
	// Uma hora de silêncio numa só volta: passa diretamente a INDISPONIVEL.
	if e := estadosPublicados(pubs, "CAIS06"); len(e) != 1 || e[0].SyncStatus != mensagens.SincIndisponivel {
		t.Fatalf("o CAIS06 (ativo) devia ter passado a INDISPONIVEL: %+v", e)
	}
}

// O sync_status de um espaço é o pior das suas fontes.
func TestVigilanteEspacoFicaComOPiorDasFontes(t *testing.T) {
	amb := novoAmbienteVigilante(t, novoC9Falso(), t0Vigilante, "SENSOR_VAGA=90s/300s,GPS=60s/120s")
	amb.evento(t, "GPS-01", "ACESSO-N", mensagens.EventoEntrada)
	amb.rel.Avancar(100 * time.Second)
	amb.evento(t, "CANCELA-N", "ACESSO-N", mensagens.EventoEntrada) // a cancela está viva, o GPS não
	inicio := amb.pub.total()
	amb.ate(t, 130*time.Second)
	e := estadosPublicados(amb.pub.desde(inicio), "ACESSO-N")
	if len(e) == 0 || e[len(e)-1].SyncStatus != mensagens.SincIndisponivel {
		t.Fatalf("ACESSO-N com o GPS calado há 130 s devia ficar INDISPONIVEL: %+v", e)
	}
	amb.evento(t, "GPS-01", "ACESSO-N", mensagens.EventoEntrada)
	e = estadosPublicados(amb.pub.desde(inicio), "ACESSO-N")
	if e[len(e)-1].SyncStatus != mensagens.SincSincronizado {
		t.Fatalf("com as duas fontes vivas devia voltar a SINCRONIZADO: %+v", e[len(e)-1])
	}
}

// Depois de um reinício, uma fonte que já estava INDISPONIVEL no C9 não gera outra anomalia nem publicações.
func TestVigilanteRetomaSemRepetirAnomalia(t *testing.T) {
	c9 := novoC9Falso()
	antes := novoAmbienteVigilante(t, c9, t0Vigilante, "SENSOR_VAGA=90s/300s")
	antes.evento(t, "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao)
	antes.ate(t, 95*time.Second)
	antes.ate(t, 305*time.Second)

	depois := novoAmbienteVigilante(t, c9, t0Vigilante.Add(400*time.Second), "SENSOR_VAGA=90s/300s")
	e := estadosPublicados(depois.pub.desde(0), "CAIS03")
	if len(e) != 1 || e[0].SyncStatus != mensagens.SincIndisponivel || e[0].Estado != mensagens.EspacoOcupado {
		t.Fatalf("no arranque o CAIS03 devia sair OCUPADO/INDISPONIVEL, como no C9: %+v", e)
	}
	inicio := depois.pub.total()
	depois.ate(t, 1000*time.Second)
	pubs := depois.pub.desde(inicio)
	if len(estadosPublicados(pubs, "CAIS03")) != 0 || anomaliasDe(pubs, "SENSOR-CAIS03", mensagens.MotivoFonteIndisponivel) != 0 {
		t.Fatalf("depois do reinício o vigilante repetiu o episódio: %+v", pubs)
	}
}

// Uma falha do C9 numa volta não muda a memória nem publica; a volta seguinte grava.
func TestVigilanteFalhaDoC9TentaNaVoltaSeguinte(t *testing.T) {
	amb := novoAmbienteVigilante(t, novoC9Falso(), t0Vigilante, "SENSOR_VAGA=90s/300s")
	amb.evento(t, "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao)
	inicio := amb.pub.total()
	amb.c9.mu.Lock()
	amb.c9.falhar = acessobd.ErrTimeout
	amb.c9.mu.Unlock()
	amb.rel.Avancar(95 * time.Second)
	if err := amb.v.Verificar(context.Background()); err == nil {
		t.Fatal("esperado o erro do C9")
	}
	amb.ate(t, 105*time.Second)
	if e := estadosPublicados(amb.pub.desde(inicio), "CAIS03"); len(e) != 1 || e[0].SyncStatus != mensagens.SincDesatualizado {
		t.Fatalf("depois da falha: %+v", e)
	}
}

// Eventos e voltas de vigilância em paralelo (para o -race): o vigilante nunca deixa DESATUALIZADO gravado
// por cima de um evento que acabou de chegar.
func TestVigilanteEmParaleloComOAplicador(t *testing.T) {
	amb := novoAmbienteVigilante(t, novoC9Falso(), t0Vigilante, "SENSOR_VAGA=90s/300s")
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			amb.v.Verificar(context.Background())
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			amb.evento(t, "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao)
			amb.rel.Avancar(time.Second)
		}
	}()
	wg.Wait()
	if s := amb.c9.syncDe("SENSOR-CAIS03", "CAIS03"); s != mensagens.SincSincronizado {
		t.Fatalf("CAIS03 recebeu eventos a cada segundo e ficou %s no C9", s)
	}
}

func TestLerLimiares(t *testing.T) {
	lim, err := LerLimiares(" SENSOR_VAGA=90s/300s , GPS=2m/10m ")
	if err != nil {
		t.Fatal(err)
	}
	if lim[mensagens.FonteSensorVaga] != (LimiarFonte{90 * time.Second, 300 * time.Second}) ||
		lim[mensagens.FonteGPS] != (LimiarFonte{2 * time.Minute, 10 * time.Minute}) || len(lim) != 2 {
		t.Fatalf("limiares lidos: %+v", lim)
	}
	if lim, err := LerLimiares(""); err != nil || len(lim) != 0 {
		t.Fatalf("vazio: %v %v", lim, err)
	}
	for _, mau := range []string{"SENSOR_VAGA", "SENSOR_VAGA=90s", "SENSOR_VAGA=90/300", "SENSOR_VAGA=300s/90s",
		"SENSOR_VAGA=0s/90s", "RADAR=90s/300s", "SENSOR_VAGA=90s/300s,SENSOR_VAGA=1m/2m"} {
		if _, err := LerLimiares(mau); err == nil {
			t.Errorf("LerLimiares(%q) devia falhar", mau)
		}
	}
}
