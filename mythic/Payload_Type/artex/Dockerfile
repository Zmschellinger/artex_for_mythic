FROM python:3.11-slim

WORKDIR /Mythic/

COPY [".docker/requirements.txt", "requirements.txt"]
RUN pip install --no-cache-dir -r requirements.txt

COPY [".", "."]

CMD ["python3", "main.py"]
