# Photon geocoder with its North America index, downloaded on first start.
FROM eclipse-temurin:21-jre
RUN apt-get update && apt-get install -y --no-install-recommends pbzip2 wget ca-certificates && rm -rf /var/lib/apt/lists/*
ADD --chmod=644 https://github.com/komoot/photon/releases/download/1.3.0/photon-1.3.0.jar /photon.jar
COPY --chmod=755 start.sh /start.sh
USER 65532:65532
WORKDIR /data
EXPOSE 2322
ENTRYPOINT ["/start.sh"]
