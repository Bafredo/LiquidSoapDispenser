#!/usr/bin/env python3
import os
import sys
import tarfile
import paramiko

SERVER_IP = os.environ.get("DEPLOY_HOST", "YOUR_SERVER_IP")
SERVER_USER = os.environ.get("DEPLOY_USER", "root")
SERVER_PASS = os.environ.get("DEPLOY_PASS", "")
REMOTE_DIR = "/opt/liquid-dispenser"
LOCAL_BACKEND_DIR = os.path.join(os.path.dirname(__file__), "backend")
TAR_FILE = os.path.join(os.path.dirname(__file__), "backend.tar.gz")

def create_tarball():
    print("[1/5] Creating deployment archive backend.tar.gz...")
    with tarfile.open(TAR_FILE, "w:gz") as tar:
        for root, dirs, files in os.walk(LOCAL_BACKEND_DIR):
            for file in files:
                if file in ["server"]: # Skip local binary
                    continue
                full_path = os.path.join(root, file)
                rel_path = os.path.relpath(full_path, LOCAL_BACKEND_DIR)
                tar.add(full_path, arcname=rel_path)
    print("Archive created successfully.")

def deploy_to_server():
    print(f"[2/5] Connecting to {SERVER_USER}@{SERVER_IP} via SSH (with auto-retry)...")
    ssh = paramiko.SSHClient()
    ssh.set_missing_host_key_policy(paramiko.AutoAddPolicy())
    
    connected = False
    for attempt in range(1, 11):
        try:
            print(f"Connection attempt {attempt}/10...")
            ssh.connect(SERVER_IP, username=SERVER_USER, password=SERVER_PASS, timeout=10)
            connected = True
            print("Connected successfully!")
            break
        except Exception as err:
            print(f"Connection failed ({err}). Retrying in 5 seconds...")
            import time
            time.sleep(5)
            
    if not connected:
        raise Exception("Could not connect to remote host after 10 attempts.")

    sftp = ssh.open_sftp()
    
    print(f"[3/5] Creating remote directory {REMOTE_DIR}...")
    ssh.exec_command(f"mkdir -p {REMOTE_DIR}")
    
    print("[4/5] Uploading deployment package via SFTP...")
    remote_tar = f"{REMOTE_DIR}/backend.tar.gz"
    sftp.put(TAR_FILE, remote_tar)
    sftp.close()

    print("[5/5] Extracting and launching Docker containers...")
    commands = [
        f"cd {REMOTE_DIR} && tar -xzf backend.tar.gz",
        f"cd {REMOTE_DIR} && (docker compose -p liquid-dispenser up -d --build || docker-compose -p liquid-dispenser up -d --build)",
        "docker ps --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'",
        "sleep 3",
        "curl -s http://localhost:8080/health"
    ]

    for cmd in commands:
        print(f"\nExecuting remote command: {cmd}")
        stdin, stdout, stderr = ssh.exec_command(cmd)
        out = stdout.read().decode()
        err = stderr.read().decode()
        if out:
            print("STDOUT:\n", out)
        if err:
            print("STDERR:\n", err)

    ssh.close()
    if os.path.exists(TAR_FILE):
        os.remove(TAR_FILE)
    print("\n✅ Deployment completed successfully!")

if __name__ == "__main__":
    try:
        create_tarball()
        deploy_to_server()
    except Exception as e:
        print(f"\n❌ Deployment failed: {e}")
        sys.exit(1)
