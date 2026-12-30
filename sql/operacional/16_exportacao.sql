-- Dono: C6 Gestão de Indicadores · T34: índices das exportações paginadas (instante, identificador) e da conservação.
-- Sem eles tudo funciona, mas cada página percorre a tabela inteira.
ALTER TABLE estado_virtual.evento_processado ADD INDEX ix_ts_evento (ts_evento, evento_id);
ALTER TABLE indicadores.indicador_utilizacao ADD INDEX ix_periodo_fim (periodo_fim, indicador_id);
