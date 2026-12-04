# Imagem de qualquer serviço Go do projeto: docker build --build-arg SERVICO=c1-aquisicao .
FROM golang:1.27-alpine AS build
ARG SERVICO
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/servico ./cmd/${SERVICO}

FROM alpine:3
RUN adduser -D -H app
USER app
COPY --from=build /out/servico /servico
ENTRYPOINT ["/servico"]
