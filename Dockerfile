FROM scratch

WORKDIR /app
COPY build/tigerclub-service /app/tigerclub-service
EXPOSE 8080
ENTRYPOINT ["/app/tigerclub-service"]
