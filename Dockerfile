FROM golang:1.27-alpine AS build
WORKDIR /src

COPY go.mod ./
RUN go mod download

COPY *.go ./

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/minicache .

FROM scratch
COPY --from=build /out/minicache /minicache

EXPOSE 31100

USER 65534:65534

ENTRYPOINT ["/minicache"]
CMD ["-addr", ":31100", "-capacity", "100"]