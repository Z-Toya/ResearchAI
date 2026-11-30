FROM python:3.12.12-slim-bookworm
WORKDIR /app
ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 ANONYMIZED_TELEMETRY=False OMP_NUM_THREADS=2 RAYON_NUM_THREADS=2 TOKENIZERS_PARALLELISM=false
COPY . /app
RUN if [ -d wheels ]; then pip install --no-cache-dir --no-index --find-links=wheels -r requirements.txt; else pip install --no-cache-dir -r requirements.txt; fi
USER 1000:1000
CMD ["python","-m","uvicorn","app.main:app","--host","0.0.0.0","--port","8001"]
