/** An upload's request, which jsdom cannot send with a file in it, as a fetch that the handlers answer. */
export class SentFiles {
  status = 0;
  statusText = "";
  responseText = "";
  withCredentials = false;
  upload = {};
  onload = () => {};
  private to = "";
  open(_: string, url: string) { this.to = url; }
  setRequestHeader() {}
  abort() {}
  send(body: FormData) {
    void fetch(this.to, { method: "POST", body }).then(async (res) => {
      this.status = res.status;
      this.responseText = await res.text();
      this.onload();
    });
  }
}
