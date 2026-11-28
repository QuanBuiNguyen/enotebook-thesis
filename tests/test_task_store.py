import tempfile
import unittest
from pathlib import Path
import importlib.util
spec = importlib.util.spec_from_file_location('task_store', Path(__file__).parents[1] / 'server/task_store.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
TaskStore = module.TaskStore


class TaskStoreTests(unittest.TestCase):
    def test_restart_preserves_results_and_marks_interrupted(self):
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / 'tasks.sqlite'
            store = TaskStore(path)
            store.save({'task_id': 'done', 'status': 'completed', 'result': {'transcript': 'hello'}})
            store.save({'task_id': 'running', 'status': 'processing'})
            restarted = TaskStore(path)
            restarted.recover_interrupted()
            self.assertEqual(restarted.get('done')['result']['transcript'], 'hello')
            self.assertEqual(restarted.get('running')['status'], 'failed')
            self.assertTrue(restarted.get('running')['error'])
            restarted.delete('done')
            self.assertIsNone(restarted.get('done'))

    def test_store_detaches_mutable_results(self):
        with tempfile.TemporaryDirectory() as d:
            store = TaskStore(Path(d) / 'tasks.sqlite')
            task = {'task_id': 'x', 'status': 'completed', 'result': {'segments': []}}
            store.save(task)
            task['result']['segments'].append('changed')
            self.assertEqual(store.get('x')['result']['segments'], [])


if __name__ == '__main__':
    unittest.main()
