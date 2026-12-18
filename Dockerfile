FROM node:22-alpine AS web
WORKDIR /web
COPY apps/admin/package*.json ./
RUN npm ci
COPY apps/admin/ ./
RUN npm run build

FROM golang:1.25-alpine AS api
WORKDIR /src
COPY server/go.* ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /tokenshop .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates
COPY --from=web /web/dist /app/web
COPY --from=api /tokenshop /app/tokenshop
USER 65532:65532
ENV TOKSHOP_CONTAINER=1
ENTRYPOINT ["/app/tokenshop"]
