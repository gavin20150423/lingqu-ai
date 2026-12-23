FROM python:3.12-slim-bookworm@sha256:632b142d1919e68b62ff253ce73cec78dc0ea7ae7809f096f50e36311ac3d0b2 AS dependencies

ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 RAYON_NUM_THREADS=1
WORKDIR /render
COPY requirements.txt .
RUN python -m pip install --timeout 40 --no-cache-dir --disable-pip-version-check --only-binary=:all: --no-deps -r requirements.txt

FROM dependencies
COPY LICENSE.auto-pelican .
COPY pelican_eval/ ./pelican_eval/
COPY server.py worker.py ./
USER 65532:65532
EXPOSE 8081
HEALTHCHECK --interval=15s --timeout=4s --retries=3 CMD ["python", "-c", "import http.client; c=http.client.HTTPConnection('127.0.0.1',8081,timeout=3); c.request('GET','/health'); assert c.getresponse().status==200"]
CMD ["python", "server.py"]
