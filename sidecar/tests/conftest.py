import os

# No test reaches a real embedding model: port 9 refuses at once. Live tests set their own.
os.environ.setdefault('RC_EMBED_URL', 'http://127.0.0.1:9/v1')
