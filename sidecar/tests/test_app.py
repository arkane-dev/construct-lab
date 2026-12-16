from fastapi.testclient import TestClient

from rc_sidecar.app import create_app

TOKEN = 'x' * 40


def test_health_needs_the_token(tmp_path):
    c = TestClient(create_app(TOKEN, str(tmp_path)))
    assert c.get('/health').status_code == 401
    assert c.get('/health', headers={'Authorization': 'Bearer wrong'}).status_code == 401
    r = c.get('/health', headers={'Authorization': f'Bearer {TOKEN}'})
    assert r.status_code == 200 and r.json()['ok'] is True
