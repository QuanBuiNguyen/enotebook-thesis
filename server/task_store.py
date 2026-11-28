"""Durable terminal ASR results; interrupted work becomes explicitly retryable.

One ASR process owns this store. Never start multiple model workers against the
same path: in-process GPU queues are not a distributed queue.
"""
import json
import sqlite3
from contextlib import contextmanager
from pathlib import Path
from time import time


class TaskStore:
    def __init__(self, path):
        self.path = str(path)
        Path(self.path).parent.mkdir(parents=True, exist_ok=True)
        with self._connect() as db:
            db.execute('CREATE TABLE IF NOT EXISTS tasks (id TEXT PRIMARY KEY, payload TEXT NOT NULL)')

    @contextmanager
    def _connect(self):
        db = sqlite3.connect(self.path, timeout=10)
        try:
            with db:
                yield db
        finally:
            db.close()

    def save(self, task):
        payload = json.dumps(task, ensure_ascii=False, allow_nan=False)
        with self._connect() as db:
            db.execute('INSERT INTO tasks(id,payload) VALUES (?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload', (task['task_id'], payload))

    def get(self, task_id):
        with self._connect() as db:
            row = db.execute('SELECT payload FROM tasks WHERE id=?', (task_id,)).fetchone()
        return json.loads(row[0]) if row else None

    def recover_interrupted(self):
        with self._connect() as db:
            for task_id, payload in db.execute('SELECT id,payload FROM tasks').fetchall():
                task = json.loads(payload)
                if task['status'] in ('pending', 'processing'):
                    task.update(status='failed', error='Dịch vụ ASR đã khởi động lại. Hãy thử lại từ bản ghi âm đã lưu.', completed_at=time())
                    db.execute('UPDATE tasks SET payload=? WHERE id=?', (json.dumps(task, ensure_ascii=False), task_id))

    def delete(self, task_id):
        with self._connect() as db:
            db.execute('DELETE FROM tasks WHERE id=?', (task_id,))

    def all(self):
        with self._connect() as db:
            return [json.loads(row[0]) for row in db.execute('SELECT payload FROM tasks')]
