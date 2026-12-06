"""The assistant's Output tool and «delete and insert» (docs/specs/delete-insert.md): the node's
data carries the key only with that mode, as the editor writes it."""
import pytest
from pydantic import ValidationError

from app.services.agent.outputs import OutputSettings, node_data


def test_a_database_output_by_delete_and_insert_carries_its_key():
    s = OutputSettings(kind="database", connection_id=4, table="sales", mode="delete_insert", keys=[" id ", "region", ""])
    assert node_data(s, None) == {"destType": "database", "connectionId": 4, "table": "sales", "mode": "delete_insert",
                                  "postSql": "", "keys": ["id", "region"]}


def test_the_other_modes_carry_no_key():
    s = OutputSettings(kind="database", connection_id=4, table="sales", mode="append", keys=["id"])
    assert "keys" not in node_data(s, None)


def test_a_key_has_at_most_twenty_columns():
    with pytest.raises(ValidationError):
        OutputSettings(kind="database", connection_id=4, table="t", mode="delete_insert", keys=[f"c{i}" for i in range(21)])
