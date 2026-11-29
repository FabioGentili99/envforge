"""users: owns the user records. Other services ask it whether a user exists."""
import os

from common import Metrics, serve

USERS = {i: {"id": i, "name": n} for i, n in enumerate(["ada", "alan", "grace", "linus", "barbara"], start=1)}
metrics = Metrics("users")


def list_users(_req, _body):
    return 200, list(USERS.values())


def get_user(req, _body):
    try:
        uid = int(req.path.rsplit("/", 1)[1])
    except ValueError:
        return 400, {"error": "user id must be a number"}
    user = USERS.get(uid)
    return (200, user) if user else (404, {"error": f"no user {uid}"})


if __name__ == "__main__":
    serve(int(os.environ.get("PORT", "8000")), metrics, {
        ("GET", "/users/"): get_user,
        ("GET", "/users"): list_users,
    })
