# Copyright 2026 The Kubeflow Authors
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

from pathlib import Path
import subprocess
import unittest

import yaml

REPO_ROOT = Path(__file__).resolve().parents[3]


def render(path):
    result = subprocess.run(
        ['kustomize', 'build', str(path)],
        check=True,
        capture_output=True,
        text=True,
    )
    return (doc for doc in yaml.safe_load_all(result.stdout) if doc)


class APIServerProbeTest(unittest.TestCase):

    def test_tls_deployment_probes_use_expected_ports(self) -> None:
        resources = render(
            REPO_ROOT /
            'manifests/kustomize/env/cert-manager/platform-agnostic-standalone-tls'
        )
        deployment = next(resource for resource in resources
                          if resource['kind'] == 'Deployment' and
                          resource['metadata']['name'] == 'ml-pipeline')
        containers = deployment['spec']['template']['spec']['containers']
        api = next(container for container in containers
                   if container['name'] == 'ml-pipeline-api-server')
        ports = {port['name']: port['containerPort'] for port in api['ports']}
        for name in ('startupProbe', 'livenessProbe'):
            with self.subTest(probe=name):
                probe = api[name]['httpGet']
                self.assertEqual(probe['path'], '/livez')
                self.assertEqual(probe.get('scheme', 'HTTP'), 'HTTP')
                self.assertEqual(probe['port'], 'live')
                self.assertEqual(ports.get(probe['port']), 8889)
        self.assertEqual(
            api['readinessProbe']['httpGet'],
            {
                'path': '/apis/v1beta1/healthz',
                'port': 8888,
                'scheme': 'HTTPS'
            },
        )


if __name__ == '__main__':
    unittest.main()
