import unittest
from cla import evaluate, statement, OWNER_USER_ID, OWNER_REPOSITORY


def user(uid, login, kind='User'):
    return dict(id=uid, login=login, type=kind)


class CLATest(unittest.TestCase):
    def setUp(self):
        self.alice = user(1, 'alice')
        self.bob = user(2, 'bob')
        self.pr = dict(number=10, user=self.alice, head={'sha': 'abc'})
        self.commits = [dict(sha='abc', author=self.alice, commit={'message': 'change'})]
        self.comment = dict(user=self.alice, body=statement(10, 'abc', 'digest'), html_url='evidence')

    def check(self, comments=None, commits=None):
        return evaluate(self.pr, self.commits if commits is None else commits,
                        [self.comment] if comments is None else comments,
                        'digest', lambda login: self.bob)

    def test_acceptance(self):
        missing, unresolved, evidence, _, exemption = self.check()
        self.assertIsNone(exemption)
        self.assertEqual((missing, unresolved, evidence), ([], [], {'alice': 'evidence'}))

    def test_missing_or_quoted_or_other_agreement(self):
        for body in ['', '> ' + self.comment['body'], self.comment['body'].replace('digest', 'other'),
                     self.comment['body'].replace('#10', '#11')]:
            self.assertEqual(self.check([dict(self.comment, body=body)])[0], ['alice'])

    def test_new_head_requires_acceptance(self):
        self.pr['head']['sha'] = 'new'
        self.assertEqual(self.check()[0], ['alice'])

    def test_other_person_cannot_accept(self):
        self.assertEqual(self.check([dict(self.comment, user=self.bob)])[0], ['alice'])

    def test_coauthor_must_accept(self):
        self.commits[0]['commit']['message'] += '\nCo-authored-by: Bob <2+bob@users.noreply.github.com>'
        self.assertEqual(self.check()[0], ['bob'])

    def test_coauthor_malformed_or_unmapped_fails(self):
        for trailer in ['Co-authored-by: Bob <bob@example.org>', 'Co-authored-by: Bob',
                        'Co-authored-by: Bob <3+bob@users.noreply.github.com>']:
            self.commits[0]['commit']['message'] = trailer
            self.assertTrue(self.check()[1])

    def test_unmapped_author_fails(self):
        self.commits[0]['author'] = None
        self.assertTrue(self.check()[1])

    def test_pr_author_and_other_commit_author(self):
        self.commits[0]['author'] = self.bob
        self.assertEqual(self.check()[0], ['bob'])

    def test_bot_does_not_sign_for_human(self):
        bot = user(3, 'automation[bot]', 'Bot')
        self.assertEqual(self.check([dict(self.comment, user=bot)])[0], ['alice'])

    def test_bot_pr_requires_human(self):
        bot = user(3, 'automation[bot]', 'Bot')
        self.pr['user'] = bot
        self.commits[0]['author'] = bot
        self.assertTrue(self.check([])[1])

    def test_deleted_acceptance_fails(self):
        self.assertEqual(self.check([])[0], ['alice'])

    def owner_check(self, author=None, commits=None, comments=None, repository=OWNER_REPOSITORY):
        owner = user(OWNER_USER_ID, 'asim')
        pr = dict(self.pr, user=owner if author is None else author)
        if commits is None:
            commits = [dict(sha='abc', author=owner, commit={'message': 'change'})]
        return evaluate(pr, commits, comments or [], 'digest', lambda login: self.bob,
                        repository=repository)

    def test_owner_only_exempt_no_false_acceptance(self):
        missing, unresolved, evidence, _, exemption = self.owner_check()
        self.assertEqual((missing, unresolved, evidence, exemption), ([], [], {}, 'asim'))
        # An account rename doesn't change the verified ID.
        renamed = user(OWNER_USER_ID, 'renamed-owner')
        commits = [dict(sha='abc', author=renamed, commit={'message': 'change'})]
        self.assertEqual(self.owner_check(author=renamed, commits=commits)[4], 'renamed-owner')

    def test_owner_alias_and_other_repository_not_exempt(self):
        impostor = user(1, 'asim')
        commits = [dict(sha='abc', author=impostor, commit={'message': 'change'})]
        self.assertEqual(self.owner_check(author=impostor, commits=commits)[0], ['asim'])
        self.assertIsNone(self.owner_check(author=impostor, commits=commits)[4])
        self.assertEqual(self.owner_check(repository='other/mu')[0], ['asim'])

    def test_owner_mixed_author_and_coauthor_not_exempt(self):
        owner = user(OWNER_USER_ID, 'asim')
        for commits in [
            [dict(sha='abc', author=self.bob, commit={'message': 'change'})],
            [dict(sha='abc', author=owner,
                  commit={'message': 'change\nCo-authored-by: Bob <2+bob@users.noreply.github.com>'})],
        ]:
            missing, unresolved, evidence, _, exemption = self.owner_check(commits=commits)
            self.assertEqual(missing, ['asim', 'bob'])
            self.assertIsNone(exemption)
            self.assertEqual(evidence, {})
            self.assertFalse(unresolved)

    def test_owner_with_unresolved_author_not_exempt(self):
        commits = [dict(sha='abc', author=None, commit={'message': 'change'})]
        missing, unresolved, _, _, exemption = self.owner_check(commits=commits)
        self.assertEqual(missing, ['asim'])
        self.assertTrue(unresolved)
        self.assertIsNone(exemption)

    def test_bot_pr_not_owner_exempt_even_with_owner_commit(self):
        bot = user(3, 'automation[bot]', 'Bot')
        missing, _, _, _, exemption = self.owner_check(author=bot)
        self.assertEqual(missing, ['asim'])
        self.assertIsNone(exemption)


if __name__ == '__main__':
    unittest.main()

class WorkflowTest(unittest.TestCase):
    def test_api_pagination(self):
        from cla import GitHub
        from unittest.mock import Mock
        api = GitHub.__new__(GitHub)
        api.request = Mock(side_effect=[[{'id': n} for n in range(100)], [{'id': 100}]])
        self.assertEqual(len(api.pages('/comments')), 101)
        self.assertIn('page=2', api.request.call_args.args[0])

    def test_main_statuses_and_head_race(self):
        import hashlib
        import json
        import os
        from pathlib import Path
        import tempfile
        from unittest.mock import patch
        from cla import main
        for race, signed, peer in [(False, True, None), (False, False, None),
                                   (True, True, None), (False, True, False),
                                   (False, True, True), (False, True, 'appeared')]:
            with self.subTest(race=race, signed=signed, peer=peer), tempfile.TemporaryDirectory() as tmp:
                event = Path(tmp) / 'event.json'
                event.write_text(json.dumps({'pull_request': {'number': 10}}))
                alice = user(1, 'alice')
                pr = dict(number=10, user=alice, head={'sha': 'abc'}, state='open', commits=1)
                digest = hashlib.sha256(Path('CLA.md').read_bytes()).hexdigest()
                comments = [dict(user=alice, body=statement(10, 'abc', digest), html_url='evidence')] if signed else []
                statuses = []

                class API:
                    lists = 0
                    def request(self, path, data=None):
                        if data is not None:
                            statuses.append(data['state'])
                            return {}
                        if statuses and race:
                            return dict(pr, head={'sha': 'new'})
                        return dict(pr, number=11) if path.endswith('/11') else pr

                    def pages(self, path):
                        if path.endswith('/pulls'):
                            self.lists += 1
                            include = peer is not None and (peer != 'appeared' or self.lists > 1)
                            return [pr, dict(pr, number=11)] if include else [pr]
                        if path.endswith('/commits'):
                            return [dict(sha='abc', author=alice, commit={'message': 'change'})]
                        if '/issues/11/' in path:
                            return [dict(comments[0], body=statement(11, 'abc', digest))] if peer is True else []
                        return comments

                env = {'GITHUB_EVENT_PATH': str(event), 'GITHUB_REPOSITORY': 'micro/mu',
                       'GITHUB_RUN_ID': '1', 'TRUSTED_SHA': 'trusted',
                       'GITHUB_STEP_SUMMARY': str(Path(tmp) / 'summary')}
                with patch.dict(os.environ, env), patch('cla.GitHub', API):
                    if race or peer == 'appeared':
                        with self.assertRaises(RuntimeError):
                            main()
                        self.assertEqual(statuses, ['pending', 'error'])
                    elif signed and peer is not False:
                        main()
                        self.assertEqual(statuses, ['pending', 'success'])
                    else:
                        with self.assertRaises(SystemExit):
                            main()
                        self.assertEqual(statuses, ['pending', 'failure'])


    def test_owner_workflow_summary_and_shared_head(self):
        import json
        import os
        from pathlib import Path
        import tempfile
        from unittest.mock import patch
        from cla import main
        owner = user(OWNER_USER_ID, 'asim')
        for external_peer in [False, True]:
            with self.subTest(external_peer=external_peer), tempfile.TemporaryDirectory() as tmp:
                event = Path(tmp) / 'event.json'
                event.write_text(json.dumps({'pull_request': {'number': 10}}))
                summary = Path(tmp) / 'summary'
                pr = dict(number=10, user=owner, head={'sha': 'abc'}, state='open', commits=1)
                peer = dict(pr, number=11, user=user(2, 'bob'))
                statuses = []
                class API:
                    def request(self, path, data=None):
                        if data is not None:
                            statuses.append(data['state'])
                            return {}
                        return peer if path.endswith('/11') else pr

                    def pages(self, path):
                        if path.endswith('/pulls'):
                            return [pr, peer] if external_peer else [pr]
                        if path.endswith('/commits'):
                            return [dict(sha='abc', author=owner, commit={'message': 'change'})]
                        return []

                env = {'GITHUB_EVENT_PATH': str(event), 'GITHUB_REPOSITORY': OWNER_REPOSITORY,
                       'GITHUB_RUN_ID': '1', 'TRUSTED_SHA': 'trusted', 'GITHUB_STEP_SUMMARY': str(summary)}
                with patch.dict(os.environ, env), patch('cla.GitHub', API):
                    if external_peer:
                        with self.assertRaises(SystemExit):
                            main()
                        self.assertEqual(statuses, ['pending', 'failure'])
                        self.assertIn('Missing: bob, asim', summary.read_text())
                    else:
                        main()
                        self.assertEqual(statuses, ['pending', 'success'])
                    self.assertIn('Owner-only policy exemption: asim', summary.read_text())
                    self.assertIn('Acceptance evidence:\n{}', summary.read_text())
