# Imagem de qualquer serviço Go do projeto: docker build --build-arg SERVICO=c1-aquisicao .
FROM golang:1.27-alpine AS build
ARG SERVICO
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# A cache do Go é comum a todos os serviços e mantém-se entre construções: só se recompila o que mudou.
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -o /out/servico ./cmd/${SERVICO}

FROM alpine:3
# /dados/exportacoes é o volume do C6 e do C0 (T34): um volume novo herda o dono desta pasta.
RUN adduser -D -H app && mkdir -p /dados/exportacoes && chown app:app /dados/exportacoes
USER app
COPY --from=build /out/servico /servico
ENTRYPOINT ["/servico"]
