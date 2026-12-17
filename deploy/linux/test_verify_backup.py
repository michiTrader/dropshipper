import pathlib
import sqlite3
import tempfile
import unittest
import zipfile

from verify_backup import verify


class VerifyBackupTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = pathlib.Path(self.temp.name)
        self.db = self.root / "source.db"
        with sqlite3.connect(self.db) as conn:
            conn.execute("CREATE TABLE sample (id INTEGER PRIMARY KEY)")
            conn.execute("INSERT INTO sample VALUES (1)")
        self.backup = self.root / "backup.zip"

    def make_zip(self, extra=None, db=True):
        with zipfile.ZipFile(self.backup, "w") as archive:
            if db:
                archive.write(self.db, "dropshipper.db")
            if extra:
                archive.writestr(*extra)

    def test_valid_snapshot_and_media(self):
        self.make_zip(("media/photo.png", b"test"))
        self.assertEqual(verify(self.backup, 1 << 20), 2)

    def test_traversal_rejected(self):
        self.make_zip(("media/../private", b"test"))
        with self.assertRaises(ValueError):
            verify(self.backup, 1 << 20)

    def test_missing_database_rejected(self):
        self.make_zip(("media/photo.png", b"test"), db=False)
        with self.assertRaises(ValueError):
            verify(self.backup, 1 << 20)

    def test_size_limit(self):
        self.make_zip()
        with self.assertRaises(ValueError):
            verify(self.backup, 100)

    def test_invalid_database_rejected(self):
        self.db.write_bytes(b"not sqlite")
        self.make_zip()
        with self.assertRaises(sqlite3.Error):
            verify(self.backup, 1 << 20)


if __name__ == "__main__":
    unittest.main()
