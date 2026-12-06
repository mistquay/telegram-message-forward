FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app

COPY --chmod=755 dist/server /app/server
# 预建数据目录并交给 nonroot 用户（UID 65532），未挂载卷时媒体目录也可写。
COPY --chown=65532:65532 dist/data /app/data

EXPOSE 8080

ENTRYPOINT ["/app/server"]
