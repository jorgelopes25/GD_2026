-- Dono: C6 Gestão de Indicadores · regras de alerta iniciais (T32), versão 1, criadas pelo SISTEMA.
SET NAMES utf8mb4;  -- o ficheiro é UTF-8 (nomes com acentos), qualquer que seja o cliente
-- INSERT IGNORE: correr outra vez não muda nada (as edições do Gestor são versões novas, não tocam na versão 1).
-- Métricas: LIMIAR usa o nome de um indicador (T31); EVENTO usa <tópico>.<acontecimento> (ver T32).

INSERT IGNORE INTO indicadores.regra_alerta
  (regra_id, versao, nome, tipo, metrica, ambito, operador, limiar, duracao_s, severidade, ativa, criada_por, criada_em)
VALUES
  ('OCUPACAO_ALTA',         1, 'Ocupação alta dos cais',          'LIMIAR', 'taxa_ocupacao',                       'TIPO:CAIS', '>=', 90, 120, 'AVISO',   TRUE, 'SISTEMA', UTC_TIMESTAMP(3)),
  ('SATURACAO_PREVISTA',    1, 'Saturação prevista dos cais',     'EVENTO', 'previsao.risco_saturacao',            'TIPO:CAIS', NULL, NULL,  0, 'AVISO',   TRUE, 'SISTEMA', UTC_TIMESTAMP(3)),
  ('CONFLITO_CAIS',         1, 'Conflito num cais',               'EVENTO', 'alocacao.CONFLITO',                   NULL,        NULL, NULL,  0, 'CRITICO', TRUE, 'SISTEMA', UTC_TIMESTAMP(3)),
  ('SEM_ESPACO',            1, 'Serviço sem cais',                'EVENTO', 'alocacao.SEM_ESPACO',                 NULL,        NULL, NULL,  0, 'CRITICO', TRUE, 'SISTEMA', UTC_TIMESTAMP(3)),
  ('FONTE_INDISPONIVEL',    1, 'Sensor indisponível',             'EVENTO', 'estado.sync.INDISPONIVEL',            NULL,        NULL, NULL,  0, 'AVISO',   TRUE, 'SISTEMA', UTC_TIMESTAMP(3)),
  ('ESCALAS_INDISPONIVEIS', 1, 'Escalas horárias indisponíveis',  'EVENTO', 'anomalia.FONTE_INDISPONIVEL.ESCALAS', NULL,        NULL, NULL,  0, 'AVISO',   TRUE, 'SISTEMA', UTC_TIMESTAMP(3)),
  ('ANOMALIAS_ELEVADAS',    1, 'Muitas anomalias na última hora', 'LIMIAR', 'anomalias',                           'TERMINAL',  '>',  50,  0, 'INFO',    TRUE, 'SISTEMA', UTC_TIMESTAMP(3));
