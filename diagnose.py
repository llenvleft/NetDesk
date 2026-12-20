"""NetDesk 1.6 local diagnostics client. Uses Python 3 standard library."""
import argparse
import getpass
import http.client
import json
from pathlib import Path
import secrets
import sys


def diagnose(port, token, path, question):
    if not 1 <= port <= 65535:
        raise ValueError("请填写应用显示的本机端口号")
    if Path(path).stat().st_size > 64 * 1024**2:
        raise ValueError("文件超过 64 MiB")
    boundary = secrets.token_hex(24)
    head = (
        f'--{boundary}\r\nContent-Disposition: form-data; name="question"\r\n\r\n'
        f'{question}\r\n--{boundary}\r\n'
        'Content-Disposition: form-data; name="pcap"; filename="sample.pcap"\r\n'
        'Content-Type: application/octet-stream\r\n\r\n'
    )
    data = head.encode() + Path(path).read_bytes() + f"\r\n--{boundary}--\r\n".encode()
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=120)
    try:
        conn.request("POST", "/api/v1/diagnose", data, {
            "Authorization": "Bearer " + token,
            "Content-Type": "multipart/form-data; boundary=" + boundary,
        })
        response = conn.getresponse()
        return response.status, json.loads(response.read())
    finally:
        conn.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="调用 NetDesk 本机离线问诊接口")
    parser.add_argument("port", type=int, help="本机诊断 API 页面显示的端口号")
    parser.add_argument("pcap", help="经典 PCAP 文件路径")
    parser.add_argument("question", help="要排查的问题")
    args = parser.parse_args()
    token = getpass.getpass("请粘贴本机诊断 API 令牌（不回显）并按回车 ")
    try:
        status, result = diagnose(args.port, token.strip(), args.pcap, args.question)
    except (OSError, ValueError, http.client.HTTPException) as exc:
        sys.exit(f"请求失败，请核对端口、文件和接口状态。{exc}")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    sys.exit(0 if status == 200 else 1)
