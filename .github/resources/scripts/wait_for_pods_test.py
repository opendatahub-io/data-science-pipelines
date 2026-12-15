#!/usr/bin/env python3
# Copyright 2026 The Kubeflow Authors
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#      http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

import os
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT_DIR = Path(__file__).parent / 'kfp-readiness'


class ReadinessInterpreterTest(unittest.TestCase):
    def run_readiness(self, pip_status: int) -> tuple[int, list[str]]:
        with tempfile.TemporaryDirectory() as tmp:
            interpreter = Path(tmp) / 'readiness python'
            interpreter.write_text(
                '#!/bin/sh\nprintf "%s\\n" "$*" >> "$CALLS"\n'
                'if [ "$1" = "-m" ]; then exit "$PIP_STATUS"; fi\n'
            )
            interpreter.chmod(0o755)
            calls = Path(tmp) / 'calls'
            result = subprocess.run(
                [
                    '/bin/bash',
                    '-c',
                    'source "$1"; wait_for_pods || exit $?',
                    'bash',
                    str(SCRIPT_DIR.parent / 'helper-functions.sh'),
                ],
                env={
                    **os.environ,
                    'PATH': tmp,
                    'CALLS': str(calls),
                    'PIP_STATUS': str(pip_status),
                    'KFP_READINESS_PYTHON': str(interpreter),
                },
                check=False,
            )
            return result.returncode, calls.read_text().splitlines()

    def test_runs_with_configured_interpreter_and_no_python_on_path(
        self,
    ) -> None:
        status, calls = self.run_readiness(pip_status=0)
        self.assertEqual(status, 0)
        install, run = calls
        self.assertTrue(install.startswith('-m pip install '))
        self.assertEqual(run, str(SCRIPT_DIR / 'wait_for_pods.py'))

    def test_install_failure_stops_before_pod_readiness(self) -> None:
        status, calls = self.run_readiness(pip_status=37)
        self.assertEqual(status, 37)
        self.assertEqual(len(calls), 1)
        self.assertTrue(calls[0].startswith('-m pip install '))


if __name__ == '__main__':
    unittest.main()
