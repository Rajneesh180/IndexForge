FROM node:22-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json ./
RUN npm install --no-audit --no-fund
COPY frontend/ ./
RUN npm run build
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY . .
COPY --from=frontend /src/web/ui ./web/ui
RUN CGO_ENABLED=0 go build -trimpath -o /indexforge ./cmd/indexforge
ARG CORPUS=data/seed.json
RUN /indexforge prepare -data "$CORPUS" -dir /generation -shards 3 && cp "$CORPUS" /snapshot.json
FROM scratch
COPY --from=build /indexforge /indexforge
COPY --from=build --chown=65532:65532 /generation /generation
COPY --from=build /snapshot.json /data/seed.json
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/indexforge","serve","-addr","0.0.0.0:8080","-data","/data/seed.json"]
