"""The pack library never deletes through a link: a pack directory placed under the data directory by hand as a
symlink to a folder elsewhere is not part of the library, and the store's tree remover refuses paths whose parent
resolves through a link. Standard library only (the store imports nothing else until a pack is validated)."""
import os
import unittest

import support
from rig2d.store import PackStore


class StoreLinksTest(unittest.TestCase):
    def setUp(self):
        self.tmp = support.short_tempdir(self)
        self.outside = os.path.join(self.tmp, "outside")
        for n in (1, 2, 3, 4):
            os.makedirs(os.path.join(self.outside, str(n)))
            with open(os.path.join(self.outside, str(n), "pack.json"), "w") as f:
                f.write("{}")
        self.store = PackStore(os.path.join(self.tmp, "data"))
        os.makedirs(self.store.packs_dir, exist_ok=True)
        os.symlink(self.outside, os.path.join(self.store.packs_dir, "foo"))

    def test_linked_pack_directory_is_not_in_the_library(self):
        self.assertEqual(self.store._versions("foo"), [])
        self.assertNotIn("foo", [p.get("id") for p in self.store.packs()])

    def test_remover_does_not_follow_the_link(self):
        with self.assertRaises(ValueError) as cm:
            self.store._remove_tree(os.path.join(self.store.packs_dir, "foo", "1"))
        self.assertIn("symlink", str(cm.exception))
        self.assertEqual(sorted(os.listdir(self.outside)), ["1", "2", "3", "4"])

    def test_remover_still_removes_real_directories(self):
        real = os.path.join(self.store.packs_dir, "bar", "1")
        os.makedirs(real)
        self.store._remove_tree(real)
        self.assertFalse(os.path.exists(real))
        self.assertTrue(os.path.isdir(os.path.join(self.outside, "1")))


if __name__ == "__main__":
    unittest.main()
