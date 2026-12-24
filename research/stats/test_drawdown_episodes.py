from fractions import Fraction as F
import unittest

from research.stats.drawdown_episodes import Episode, drawdown_episodes


class DrawdownEpisodes(unittest.TestCase):
    def test_recovered_then_open(self):
        nav = [500, 450, 475, 500, 490, 460]
        self.assertEqual(drawdown_episodes(iter(nav)), (
            Episode(0, 1, 3, F(1, 10)), Episode(3, 5, None, F(2, 25))))
        self.assertEqual(nav, [500, 450, 475, 500, 490, 460])

    def test_prefix_invariance_and_ties(self):
        path = [500, 500, 450, 450, 501, 480, 510, 501, 0, 600, 599]
        expected = (Episode(1, 2, 4, F(1, 10)), Episode(4, 5, 6, F(21, 501)),
                    Episode(6, 8, 9, F(1)), Episode(9, 10, None, F(1, 600)))
        self.assertEqual(drawdown_episodes(path), expected)
        for n in range(len(path)+1):
            closed = tuple(e for e in drawdown_episodes(path[:n]) if e.recovery is not None)
            self.assertEqual(closed, tuple(e for e in expected if e.recovery is not None
                                           and e.recovery < n))

    def test_exact_near_recovery(self):
        eps = F(1, 10**60)
        nav = [F(1), F(2, 3), 1-eps]
        self.assertEqual(drawdown_episodes(nav), (Episode(0, 1, None, F(1, 3)),))
        self.assertEqual(drawdown_episodes(nav + [1]), (Episode(0, 1, 3, F(1, 3)),))
        for values in ([], [1], [1, 1, 2, 2]):
            self.assertEqual(drawdown_episodes(values), ())

    def test_no_lossy_inputs(self):
        for path in ([0], [-1], [1, -1], [True], [1, 0.9], [1, "1/2"], [1, None]):
            with self.subTest(path=path), self.assertRaises(ValueError):
                drawdown_episodes(path)
