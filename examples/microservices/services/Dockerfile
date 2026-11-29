FROM python:3.12-alpine
WORKDIR /app
COPY *.py ./
ENV PORT=8000
EXPOSE 8000
# Each node chooses its service with `command`; users is the default.
CMD ["python", "-u", "users.py"]
