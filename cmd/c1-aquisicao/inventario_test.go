package main

import (
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func TestInventarioIgnoraVersoesAntigas(t *testing.T) {
	inv := NovoInventario()
	aplicar(t, inv, elementoFonte("SENSOR-CAIS01", 2, mensagens.Fonte{FonteID: "SENSOR-CAIS01", TipoFonte: mensagens.FonteSensorVaga, EspacoID: "CAIS01", Ativa: true}))
	aplicar(t, inv, elementoFonte("SENSOR-CAIS01", 1, mensagens.Fonte{FonteID: "SENSOR-CAIS01", TipoFonte: mensagens.FonteSensorVaga, EspacoID: "CAIS01", Ativa: false}))
	if f, _ := inv.Fonte("SENSOR-CAIS01"); !f.Ativa {
		t.Fatal("uma versão mais antiga não pode sobrepor a atual")
	}
	aplicar(t, inv, elementoFonte("SENSOR-CAIS01", 2, mensagens.Fonte{FonteID: "SENSOR-CAIS01", TipoFonte: mensagens.FonteSensorVaga, EspacoID: "CAIS01", Ativa: false}))
	if f, _ := inv.Fonte("SENSOR-CAIS01"); !f.Ativa {
		t.Fatal("a mesma versão também é ignorada")
	}
}

func TestInventarioRemoveEMantemAVersao(t *testing.T) {
	inv := NovoInventario()
	aplicar(t, inv, elementoFonte("SENSOR-CAIS01", 1, mensagens.Fonte{FonteID: "SENSOR-CAIS01", TipoFonte: mensagens.FonteSensorVaga, EspacoID: "CAIS01", Ativa: true}))
	aplicar(t, inv, mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoFonte, ID: "SENSOR-CAIS01", Versao: 2, Removido: true})
	if _, ok := inv.Fonte("SENSOR-CAIS01"); ok {
		t.Fatal("removido=true devia apagar a fonte")
	}
	// Uma versão antiga que chegue depois da remoção não a devolve.
	aplicar(t, inv, elementoFonte("SENSOR-CAIS01", 1, mensagens.Fonte{FonteID: "SENSOR-CAIS01", TipoFonte: mensagens.FonteSensorVaga, EspacoID: "CAIS01", Ativa: true}))
	if _, ok := inv.Fonte("SENSOR-CAIS01"); ok {
		t.Fatal("uma versão antiga não pode reaparecer depois de removida")
	}
}

func TestFontePorIdentificadorExterno(t *testing.T) {
	inv := NovoInventario()
	uuid := "UUID-TELEMOVEL"
	aplicar(t, inv, elementoFonte("GPS-01", 1, mensagens.Fonte{FonteID: "GPS-01", TipoFonte: mensagens.FonteGPS, EspacoID: "ACESSO-N", Ativa: true, IdentificadorExterno: &uuid}))
	f, ok := inv.FontePorExterno(uuid)
	if !ok || f.FonteID != "GPS-01" {
		t.Fatalf("FontePorExterno(%s) = %v, %v", uuid, f, ok)
	}
	if _, ok := inv.FontePorExterno("desconhecido"); ok {
		t.Fatal("um identificador externo desconhecido não devia encontrar nada")
	}
}

func TestEspacoNoInventario(t *testing.T) {
	inv := inventarioDeTeste(t)
	if e, ok := inv.Espaco("CAIS01"); !ok || e.Tipo != mensagens.EspacoCais {
		t.Fatalf("Espaco(CAIS01) = %v, %v", e, ok)
	}
	if fontes, espacos := inv.Tamanho(); fontes != 3 || espacos != 2 {
		t.Fatalf("tamanho = %d fontes, %d espaços", fontes, espacos)
	}
}
