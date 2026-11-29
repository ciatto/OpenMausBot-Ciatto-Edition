const fs=require("fs"),net=require("net"),crypto=require("crypto"),{spawn,spawnSync}=require("child_process");
const tag=process.argv[2],root="/data/qa",sock=root+"/rfb.sock";
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
function field(b){const n=Buffer.alloc(2);n.writeUInt16BE(b.length);return Buffer.concat([n,b]);}
function auth(path){fs.writeFileSync(path,Buffer.concat([Buffer.from([255,255]),field(Buffer.alloc(0)),field(Buffer.from("20")),field(Buffer.from("MIT-MAGIC-COOKIE-1")),field(crypto.randomBytes(16))]),{mode:0o600})}
async function main(){
 fs.mkdirSync(root,{mode:0o700});auth(root+"/Xauthority");auth(root+"/wrong");fs.writeFileSync(root+"/identity",tag);
 const env={...process.env,DISPLAY:":20",XAUTHORITY:root+"/Xauthority",HOME:"/data"};
 const x=spawn("/usr/bin/Xvnc",[":20","-geometry","640x480","-depth","24","-rfbport","-1","-rfbunixpath",sock,"-rfbunixmode","0600","-SecurityTypes","None","-nolisten","tcp","-auth",env.XAUTHORITY,"-SendCutText=0","-SendPrimary=0"],{env,stdio:["ignore","ignore","pipe"]});
 let log="";x.stderr.on("data",b=>log=(log+b).slice(-1500));
 try{
  for(let i=0;i<50&&!fs.existsSync(sock)&&x.exitCode===null;i++)await sleep(200);
  if(!fs.existsSync(sock))throw Error("Xvnc startup: "+log);
  if((fs.statSync(sock).mode&511)!==384)throw Error("socket permissions");
  if(spawnSync("xdpyinfo",[],{env,timeout:5000,stdio:"ignore"}).status!==0)throw Error("X client failed");
  if(spawnSync("xdpyinfo",[],{env:{...env,XAUTHORITY:root+"/wrong"},timeout:5000,stdio:"ignore"}).status===0)throw Error("wrong X cookie accepted");
  const c=net.connect(sock);c.setTimeout(5000,()=>c.destroy(Error("RFB timeout")));
  const stream=c[Symbol.asyncIterator]();let pending=Buffer.alloc(0);
  async function read(n){while(pending.length<n){const q=await stream.next();if(q.done)throw Error("RFB EOF");pending=Buffer.concat([pending,q.value])}const v=pending.subarray(0,n);pending=pending.subarray(n);return v}
  try{
   const version=await read(12);if(version.toString()!=="RFB 003.008\n")throw Error("version");
   c.write(version);const types=await read((await read(1))[0]);if(!types.includes(1))throw Error("security type");c.write(Buffer.from([1]));if((await read(4)).readUInt32BE()!==0)throw Error("security result");c.write(Buffer.from([1]));
   const size=await read(4),w=size.readUInt16BE(),h=size.readUInt16BE(2),fmt=await read(16);await read((await read(4)).readUInt32BE());if(w!==640||h!==480)throw Error("display size");
   c.write(Buffer.from([2,0,0,1,0,0,0,0]));const request=Buffer.alloc(10);request[0]=3;request.writeUInt16BE(w,6);request.writeUInt16BE(h,8);c.write(request);
   const update=await read(4);if(update[0]!==0||update.readUInt16BE(2)<1)throw Error("frame update");
   const rect=await read(12),rw=rect.readUInt16BE(4),rh=rect.readUInt16BE(6);if(rect.readInt32BE(8)!==0||rw*rh===0)throw Error("raw rectangle");const pixels=await read(rw*rh*(fmt[0]/8));
   const listeners=["/proc/net/tcp","/proc/net/tcp6"].filter(p=>fs.existsSync(p)).flatMap(p=>fs.readFileSync(p,"utf8").split("\n").slice(1).filter(l=>l.trim().split(/\s+/)[3]==="0A"));
   if(listeners.length||fs.readFileSync(root+"/identity","utf8")!==tag)throw Error("isolation invariant");
   console.log(JSON.stringify({result:"DESKTOP_PASS",tag,uid:process.getuid(),width:w,height:h,pixelBytes:pixels.length,frameSHA:crypto.createHash("sha256").update(pixels).digest("hex"),wrongCookieRejected:true,tcpListeners:0}));
  }finally{c.destroy()}
 }finally{x.kill("SIGTERM");await Promise.race([new Promise(r=>x.once("exit",r)),sleep(2000)]);if(x.exitCode===null)x.kill("SIGKILL")}
}
main().catch(e=>{console.error(e.message);process.exitCode=1})
