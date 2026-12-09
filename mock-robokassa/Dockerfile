FROM python:3.12-alpine

WORKDIR /app
COPY server.py .

ENV PORT=8090 \
    MOCK_CONFIG=/config/config.json \
    PYTHONUNBUFFERED=1

EXPOSE 8090
USER nobody

CMD ["python", "server.py"]
