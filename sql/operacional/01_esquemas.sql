-- Pentágono TwinPark — instância MySQL operacional
-- Um esquema por domínio; o componente dono de cada esquema está indicado (Anexo A.3).
-- Corre só na primeira vez que o volume é criado (para repetir: docker compose down -v).

CREATE DATABASE IF NOT EXISTS estado_virtual CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;  -- C2
CREATE DATABASE IF NOT EXISTS topologia      CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;  -- C3
CREATE DATABASE IF NOT EXISTS alocacao       CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;  -- C4
CREATE DATABASE IF NOT EXISTS previsao       CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;  -- C5
CREATE DATABASE IF NOT EXISTS indicadores    CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;  -- C6
CREATE DATABASE IF NOT EXISTS leitura        CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;  -- C0
