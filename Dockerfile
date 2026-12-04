FROM golang:1.23-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /indexforge ./cmd/indexforge
FROM scratch
COPY --from=build /indexforge /indexforge
COPY data/seed.json /data/seed.json
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/indexforge","serve","-addr","0.0.0.0:8080","-data","/data/seed.json"]
