import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

with tempfile.TemporaryDirectory() as tmp:
    root = Path(tmp)
    script = root / 'speak.py'
    script.write_text((Path(__file__).parents[1] / 'src' / 'speech').read_text().replace('sys.platform', "os.environ['TEST_PLATFORM']"))
    bindir = root / 'bin'
    bindir.mkdir()
    message = root / 'message'
    message.write_text('Telegram\nAlice\n1\nimage/gif\ntest.gif\nhello')
    log = root / 'log'
    env = dict(os.environ, TMPDIR=tmp, PATH=str(bindir), LOG=str(log), TEST_PLATFORM='linux')
    def command(name, body):
        p = bindir / name
        p.write_text('#!/bin/sh\n' + body + '\n')
        p.chmod(0o755)
    command('notify-send', 'printf "%s\\n" "$*" >> "$LOG"')
    result = subprocess.run([sys.executable, str(script), str(message)], env=env)
    assert result.returncode == 1 and 'Install espeak-ng' in log.read_text()
    log.unlink()
    command('espeak', 'printf "espeak %s\\n" "$*" >> "$LOG"; cat >> "$LOG"')
    # cat is provided explicitly because PATH is intentionally isolated.
    (bindir / 'cat').symlink_to('/bin/cat')
    subprocess.run([sys.executable, str(script), str(message)], env=env, check=True)
    deadline = time.monotonic() + 3
    while (not log.exists() or 'hello' not in log.read_text()) and time.monotonic() < deadline:
        time.sleep(0.05)
    assert 'espeak --stdin' in log.read_text() and 'Telegram message from Alice. GIF. hello' in log.read_text()
    time.sleep(0.7)
    log.unlink()
    command('say', 'printf "say\\n" >> "$LOG"; cat >> "$LOG"')
    env['TEST_PLATFORM'] = 'darwin'
    subprocess.run([sys.executable, str(script), str(message)], env=env, check=True)
    deadline = time.monotonic() + 3
    while (not log.exists() or 'hello' not in log.read_text()) and time.monotonic() < deadline:
        time.sleep(0.05)
    assert 'say\nTelegram message from Alice. GIF. hello' in log.read_text()
    print('Linux fallback, missing-engine notification, and macOS selection: OK')

    # A second invocation stops the active speech process without blocking nchat.
    time.sleep(0.7)
    log.unlink()
    command('say', 'printf "started\\n" >> "$LOG"; exec /bin/sleep 10')
    start = time.monotonic()
    subprocess.run([sys.executable, str(script), str(message)], env=env, check=True)
    assert time.monotonic() - start < 2
    deadline = time.monotonic() + 3
    while not log.exists() and time.monotonic() < deadline:
        time.sleep(0.05)
    assert log.exists()
    subprocess.run([sys.executable, str(script), str(message)], env=env, check=True)
    import fcntl
    lock = root / f'nchat-speech-{os.getuid()}.lock'
    deadline = time.monotonic() + 3
    with lock.open() as handle:
        while True:
            try:
                fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
                break
            except BlockingIOError:
                assert time.monotonic() < deadline
                time.sleep(0.05)
    print('Background speech toggle: OK')
