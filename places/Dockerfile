# Monthly load of Overture Maps places into the site's database.
FROM python:3.13-slim
RUN pip install --no-cache-dir overturemaps==2.2.0 "psycopg[binary]==3.2.*"
COPY load.py /load.py
USER 65532:65532
ENTRYPOINT ["python", "-I", "/load.py"]
