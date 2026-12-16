# The official Go image, from a mirror that asks for no login (Docker Hub
# has refused anonymous pulls from CI before).
FROM public.ecr.aws/docker/library/golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go test ./... \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /porthole .

# Nothing but the program: no shell, no package manager, no libraries. The
# fonts and the time zones are inside it.
FROM scratch
COPY --from=build /porthole /porthole
# For asking the weather service over HTTPS.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
USER 1000:1000
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/porthole"]
