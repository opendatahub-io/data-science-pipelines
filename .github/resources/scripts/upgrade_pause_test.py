"""Verify the pinned MLMD upgrade lanes and production hold."""

from pathlib import Path
import subprocess
import sys
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[3]
RUNNER = ROOT / '.github/resources/scripts/run-mlmd-upgrade.sh'


class UpgradeWorkflowTest(unittest.TestCase):

    def test_both_upgrade_modes_run_the_pinned_fixture(self):
        workflow = yaml.safe_load(
            (ROOT / '.github/workflows/upgrade-test.yml').read_text())
        jobs = workflow['jobs']
        lane = jobs['mlmd-upgrade-test']
        self.assertEqual(lane['needs'], 'build')
        self.assertNotIn('if', jobs['build'])
        self.assertIn('KFP_ENABLE_MLMD_UPGRADE_TESTS',
                      jobs['upgrade-test']['if'])
        self.assertEqual(
            lane['strategy']['matrix']['upgrade_mode'],
            ['cli-first', 'startup-only'],
        )
        steps = {step['name']: step for step in lane['steps']}
        self.assertIn(
            '555bfa60a70da88c594960bdacfd78fa7c061043',
            steps['Deploy pinned KFP 2.18.0']['run'],
        )
        self.assertIn(
            'run-mlmd-upgrade.sh',
            steps['Verify pinned upgrade and rollback']['run'],
        )
        standalone_cli = steps['Build and verify the release migration CLI'][
            'run']
        self.assertIn('build-mlmd-migrate.sh', standalone_cli)
        self.assertIn('"$RUNNER_TEMP/mlmd-upgrade-evidence"', standalone_cli)
        self.assertIn(
            '-tags=mlmd_migration_test',
            steps['Build and load the disposable migration binaries']['run'],
        )
        runner = RUNNER.read_text()
        self.assertIn('production MLMD migration is disabled', runner)
        self.assertIn('verify_mlmd_upgrade.py history ', runner)
        self.assertIn('mlmd-upgrade-helpers.sh', runner)
        self.assertIn('verify_cli_contention', runner)
        stages = [
            'verify_api legacy-baseline --legacy',
            '\nstart_startup_ddl_capture\n',
            'verify_api native-upgrade',
            'verify_api native-without-mlmd',
            '\nfinish_startup_ddl_capture\n',
            'verify_mlmd_upgrade.py runtime ',
            'DROP DATABASE mlpipeline; CREATE DATABASE mlpipeline',
            'verify_api legacy-rollback --legacy',
        ]
        positions = [runner.index(stage) for stage in stages]
        self.assertEqual(positions, sorted(positions))
        self.assertIn('transfer-receipts-before.tsv', runner)
        self.assertIn('transfer-receipts-after.tsv', runner)
        self.assertIn(
            'apiserver', steps['Download target images from this workflow']
            ['with']['pattern'])
        self.assertIn('image-provenance.json',
                      steps['Load the target images']['run'])
        self.assertIn('candidate.json', runner)
        evidence = steps['Retain migration verification evidence']
        self.assertEqual(evidence['if'], '${{ !cancelled() }}')
        self.assertIn('matrix.upgrade_mode', evidence['with']['name'])
        self.assertEqual(
            evidence['with']['path'],
            '${{ runner.temp }}/mlmd-upgrade-evidence/',
        )
        self.assertIn(
            '"$RUNNER_TEMP/mlmd-upgrade-evidence"',
            steps['Verify pinned upgrade and rollback']['run'],
        )

    def test_cutover_installs_overlay_config_before_the_api(self):
        manifests = ROOT / '.github/resources/manifests/base'
        dns = yaml.safe_load((manifests / 'dns-config.yaml').read_text())
        dns['metadata']['namespace'] = 'kubeflow'
        deployment = yaml.safe_load(
            (manifests / 'apiserver-env.yaml').read_text())
        deployment['metadata']['namespace'] = 'kubeflow'
        job = {'kind': 'Job', 'metadata': {'name': 'unrelated'}}
        command = [
            sys.executable,
            str(ROOT / '.github/resources/scripts/mlmd_upgrade_deployment.py'),
            'api:test',
            'startup-only',
        ]
        result = subprocess.run(
            command,
            input=yaml.safe_dump_all([job, deployment, dns]),
            text=True,
            capture_output=True,
            check=True,
        )
        config, api = yaml.safe_load_all(result.stdout)
        self.assertEqual(dns, config)
        self.assertEqual(0, api['spec']['replicas'])
        (container,) = api['spec']['template']['spec']['containers']
        self.assertEqual('api:test', container['image'])
        self.assertIn(
            {
                'name': 'METADATA_GRPC_SERVICE_HOST',
                'value': 'metadata-grpc-service',
            },
            container['env'],
        )
        for objects in ([deployment], [deployment, dns, dns]):
            result = subprocess.run(
                command,
                input=yaml.safe_dump_all(objects),
                text=True,
                capture_output=True,
            )
            self.assertNotEqual(0, result.returncode)
            self.assertIn(
                'expected one kubeflow ConfigMap named dns-config',
                result.stderr,
            )

    def test_disposable_upgrade_applies_and_revokes_scoped_mlmd_permissions(
        self,) -> None:
        runner = RUNNER.read_text()
        apply_grant = runner.index('kubectl apply -f "$migration_rbac"')
        self.assertLess(
            runner.index('apply -f "$root/native-api.yaml"'),
            runner.index('render-migration-rbac.sh'),
        )
        self.assertLess(runner.index('render-migration-rbac.sh'), apply_grant)
        self.assertLess(
            apply_grant,
            runner.index('scale deployment ml-pipeline --replicas=1',
                         apply_grant),
        )
        self.assertIn('delete --ignore-not-found -f "$migration_rbac"', runner)
        self.assertIn('revoke_migration_rbac ||', runner)
        self.assertLess(
            runner.index('\nrevoke_migration_rbac\n'),
            runner.index('rollout restart deployment/ml-pipeline'),
        )
