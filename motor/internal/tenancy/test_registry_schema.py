"""Schema contract tests. These do not test Go login or workspace API authorization."""
import pathlib
import sqlite3
import unittest

SCHEMA = pathlib.Path(__file__).with_name("registry_v1.sql").read_text()


class RegistryTests(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(":memory:")
        self.addCleanup(self.db.close)
        self.db.execute("PRAGMA foreign_keys = ON")
        self.db.executescript(SCHEMA)
        self.db.executemany("INSERT INTO users VALUES (?, '', 1)", [("u1",), ("u2",)])
        self.db.executemany(
            "INSERT INTO workspaces VALUES (?, ?, ?, 'COP', 1)",
            [("w1", "Products", "products"), ("w2", "Services", "services"), ("w3", "Mixed", "mixed")],
        )
        self.db.executemany(
            "INSERT INTO memberships VALUES (?, ?, 'owner', 1)", [("w1", "u1"), ("w2", "u1"), ("w3", "u2")]
        )

    def test_multiple_businesses_per_user(self):
        workspaces = self.db.execute(
            "SELECT w.id FROM workspaces w JOIN memberships m ON m.workspace_id=w.id "
            "WHERE m.user_id=? ORDER BY w.id", ("u1",)
        ).fetchall()
        self.assertEqual(workspaces, [("w1",), ("w2",)])

    def test_unauthorized_workspace_not_in_membership_query(self):
        match = self.db.execute(
            "SELECT 1 FROM memberships WHERE workspace_id=? AND user_id=?", ("w3", "u1")
        ).fetchone()
        self.assertIsNone(match)

    def test_identity_subject_unique_even_if_email_changes(self):
        self.db.execute("INSERT INTO auth_identities VALUES ('google','sub1','u1','same@example.test',1)")
        self.db.execute("INSERT INTO auth_identities VALUES ('google','sub2','u2','same@example.test',1)")
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute("INSERT INTO auth_identities VALUES ('google','sub1','u2','different@example.test',1)")

    def test_invalid_membership_and_roles_rejected(self):
        for sql in (
            "INSERT INTO memberships VALUES ('missing','u1','owner',1)",
            "INSERT INTO memberships VALUES ('w1','u2','superadmin',1)",
        ):
            with self.assertRaises(sqlite3.IntegrityError):
                self.db.execute(sql)

    def test_sessions_require_hash_and_valid_lifetime(self):
        for digest, expires in (("raw", 2), ("z" * 64, 2), ("a" * 64, 1)):
            with self.assertRaises(sqlite3.IntegrityError):
                self.db.execute("INSERT INTO user_sessions VALUES (?, 'u1', 1, ?, NULL)", (digest, expires))
        self.db.execute("INSERT INTO user_sessions VALUES (?, 'u1', 1, 2, NULL)", ("a" * 64,))

    def test_registry_migration_idempotent(self):
        self.db.commit()
        self.db.executescript(SCHEMA)
        self.assertEqual(self.db.execute("SELECT count(*) FROM memberships").fetchone(), (3,))


if __name__ == "__main__":
    unittest.main()
