# The sample data: the generator (Faker + numpy + pandas) and the seed that builds the
# «Sample» folder through Tabularia's API. It runs once and ends.
#
# Published as jumpasaservice/tabularia-sampledb:<version of Tabularia>; from a clone:
#   docker build -t tabularia-sampledb:local infrastructure/sampledb
# It needs nothing but its own files: any user, a read-only root filesystem.
FROM python:3.12-slim-bookworm
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir --disable-pip-version-check -r requirements.txt
COPY . .
# the user of Tabularia's other images: on Docker Compose it reads the gateway's start-up
# token, which only that user can
USER 10001:10001
ENTRYPOINT ["python", "generate.py"]
