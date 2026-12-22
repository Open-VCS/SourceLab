import copy
import unittest

from native_lore_cold_fixture import tables, validate_table


class TestLockTableFence(unittest.TestCase):
    def setUp(self):
        self.table = next(t for t in tables() if t["TableName"] == "cold-locks")
        self.table["TableStatus"] = "ACTIVE"
        for idx in self.table["GlobalSecondaryIndexes"]:
            idx["IndexStatus"] = "ACTIVE"

    def test_complete(self):
        validate_table("cold-locks", self.table)

    def test_incomplete(self):
        for problem in ("wrong type", "projection", "index not ready", "missing index", "table not ready"):
            with self.subTest(problem=problem):
                actual = copy.deepcopy(self.table)
                idx = actual["GlobalSecondaryIndexes"][0]
                if problem == "wrong type":
                    actual["AttributeDefinitions"][0]["AttributeType"] = "N"
                elif problem == "projection":
                    idx["Projection"] = {"ProjectionType": "KEYS_ONLY"}
                elif problem == "index not ready":
                    idx["IndexStatus"] = "CREATING"
                elif problem == "missing index":
                    actual["GlobalSecondaryIndexes"].pop()
                else:
                    actual["TableStatus"] = "RESTORING"
                with self.assertRaises(RuntimeError):
                    validate_table("cold-locks", actual)


if __name__ == "__main__":
    unittest.main()
