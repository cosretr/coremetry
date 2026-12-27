import http.server, os, sys, uuid
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s):
        n=int(s.headers.get('Content-Length',0)); b=s.rfile.read(n) if n else b''
        if not n:
            while True:
                l=int(s.rfile.readline().strip() or b'0',16)
                if l==0: s.rfile.readline(); break
                b+=s.rfile.read(l); s.rfile.readline()
        open(os.path.join(sys.argv[1], s.path.strip('/').replace('/','_')+'-'+uuid.uuid4().hex),'wb').write(b)
        s.send_response(200); s.send_header('Content-Length','0'); s.end_headers()
    def log_message(s,*a): pass
http.server.ThreadingHTTPServer(('127.0.0.1',4318),H).serve_forever()
