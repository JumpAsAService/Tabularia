"""A fill interrupted half way is begun again, and a whole one is left alone.

Needs the sample PostgreSQL (its generator and ClickHouse are stand-ins), so it is skipped without
SAMPLEDB_TEST_PG=1; in the image, next to an empty postgres:16-alpine with shop/shop:

    python -m unittest -v test_fill_twice
"""
import os
import sys
import unittest
from unittest import mock

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))


@unittest.skipUnless(os.getenv("SAMPLEDB_TEST_PG"), "SAMPLEDB_TEST_PG is not set")
class FillTwice(unittest.TestCase):
    def setUp(self):
        import generate
        import psycopg2
        import seed_tabularia as seed

        self.generate, self.seed = generate, seed
        self.pg = psycopg2.connect(**seed.PG)
        self.pg.autocommit = True
        self.addCleanup(self.pg.close)
        self.sql("DROP SCHEMA IF EXISTS vendite CASCADE; CREATE SCHEMA vendite; CREATE TABLE vendite.ordini (id int)")

    def sql(self, text):
        with self.pg.cursor() as cur:
            cur.execute(text)

    def filled_again(self):
        with mock.patch.object(self.generate, "main") as fill, mock.patch.object(self.seed, "log"), \
             mock.patch.multiple(self.generate, ensure_ref=mock.Mock(return_value=False), ensure_quotazioni=mock.Mock(return_value=False),
                                 ensure_experiments=mock.Mock(return_value=False)), \
             mock.patch("clickhouse_connect.get_client"):
            self.seed.prepare_databases()
        return fill.called

    def test_empty_whole_and_half_way(self):
        self.assertTrue(self.filled_again())  # no orders
        self.sql("INSERT INTO vendite.ordini VALUES (1)")
        self.assertFalse(self.filled_again())  # orders and no note: whole
        self.sql(f"COMMENT ON SCHEMA vendite IS '{self.generate.FILLING}'")
        self.assertTrue(self.filled_again())  # orders, and the note of a fill that never ended
        self.sql("COMMENT ON SCHEMA vendite IS NULL")
        self.assertFalse(self.filled_again())


if __name__ == "__main__":
    unittest.main()
