"""Start the service: python -m rc_sidecar

Takes a free port on 127.0.0.1, prints `RC_READY <port>` for the app, then serves.
It exits when its stdin closes, so it never outlives the app, even after a crash.
"""
import os
import socket
import sys
import threading

import uvicorn

from .app import create_app


def watch_parent():
    """The app holds our stdin open. EOF means it's gone."""
    try:
        while sys.stdin.buffer.read(1024):
            pass
    finally:
        os._exit(0)


def main():
    token = os.environ.get('RC_TOKEN', '')
    if len(token) < 32:
        sys.exit('RC_TOKEN must be set to the session token (32+ characters)')
    sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    sock.bind(('127.0.0.1', 0))
    port = sock.getsockname()[1]
    threading.Thread(target=watch_parent, daemon=True).start()
    server = uvicorn.Server(uvicorn.Config(create_app(token), log_level='warning', access_log=False))
    print(f'RC_READY {port}', flush=True)
    server.run(sockets=[sock])


if __name__ == '__main__':
    main()
