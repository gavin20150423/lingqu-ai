import { afterEach, describe, expect, it, vi } from 'vitest'
import { consumeChat, getChatModels, searchWeb, streamChat, streamWebAnswer } from '../studioChat'

afterEach(() => vi.unstubAllGlobals())

describe('chat search sources', () => {
  const {signal}=new AbortController()
  it('uses only the supplied question and keeps unique public HTTP citations', async () => {
    const fetch=vi.fn().mockResolvedValue(Response.json({output:[
      {content:[{text:'a source',annotations:[{type:'url_citation',url:'https://example.org/',title:'Original'}]}]},
      {action:{sources:[{url:'https://example.org'},{url:'javascript:alert(1)'},{url:'https://user:pass@host/'}]}}
    ]}))
    vi.stubGlobal('fetch',fetch)
    const sources=await searchWeb('test','one','question',false,signal)
    expect(sources).toEqual([{title:'Original',url:'https://example.org/',snippet:'a source'}])
    expect(fetch.mock.calls[0][0]).toEqual('/v1/responses')
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toMatchObject({input:'question',store:false,model:'one',tool_choice:'required'})
  })
  it('rejects text without evidence and handles the native search endpoint', async () => {
    const fetch=vi.fn().mockResolvedValueOnce(Response.json({output:[{content:[{text:'no references'}]}]}))
      .mockResolvedValueOnce(Response.json({results:[{url:'https://example.org/news',snippet:'news'}]}))
    vi.stubGlobal('fetch',fetch)
    await expect(searchWeb('test','one','question',false,signal)).rejects.toThrow('联网来源')
    expect(await searchWeb('test','one','question',true,signal)).toHaveLength(1)
    expect(fetch.mock.calls[1][0]).toBe('/web_search')
  })
})

function chunks(data: string) {
  const bytes = new TextEncoder().encode(data)
  return new Response(new ReadableStream({
    start(controller) {
      for (const byte of bytes) controller.enqueue(Uint8Array.of(byte))
      controller.close()
    }
  }))
}
const event = 'data: {"choices":[{"delta":{"content":"你好"}}]}'

function responses(...events: unknown[]) {
  return chunks(events.map(item => 'data: '+JSON.stringify(item)+'\r\n\r\n').join(''))
}

// Keep the transport open while asserting intermediate output. Returning
// a pre-filled Response would also pass if the client read the entire body.
function openStream() {
  let controller!: ReadableStreamDefaultController<Uint8Array>
  const body = new ReadableStream<Uint8Array>({ start(c) { controller = c } })
  const response = new Response(body, { headers: { 'content-type': 'text/event-stream; charset=utf-8' } })
  const fetch = vi.fn().mockResolvedValue(response)
  vi.stubGlobal('fetch', fetch)
  const send = (data: unknown) => controller.enqueue(new TextEncoder().encode(
    'data: ' + (data === '[DONE]' ? data : JSON.stringify(data)) + '\r\n\r\n'
  ))
  return { send, fetch, close: () => controller.close() }
}

describe('open SSE connections', () => {
  const { signal } = new AbortController()
  it('delivers visible content before stop, usage and DONE', async () => {
    const { send, fetch } = openStream()
    const append = vi.fn()
    const connected = vi.fn()
    const done = streamChat('test', 'm', [], signal, append, undefined, 'max', connected)
    expect(fetch.mock.calls[0][1].headers.Accept).toBe('text/event-stream')
    send({ choices: [{ delta: { role: 'assistant' } }] })
    send({ choices: [{ delta: { reasoning_content: 'private' } }] })
    await vi.waitFor(() => expect(connected).toHaveBeenCalledOnce())
    expect(append).not.toHaveBeenCalled()
    send({ choices: [{ delta: { content: '第一段' } }] })
    await vi.waitFor(() => expect(append.mock.calls).toEqual([['第一段']]))
    send({ choices: [{ delta: { content: '第二段' } }] })
    await vi.waitFor(() => expect(append).toHaveBeenLastCalledWith('第二段'))
    send({ choices: [{ finish_reason: 'stop' }] })
    send({ choices: [], usage: { prompt_tokens: 7, completion_tokens: 3 } })
    send('[DONE]')
    expect((await done).usage).toEqual({ input: 7, output: 3 })
  })

  it.each([
    { type:'response.output_text.annotation.added', annotation:{ type:'url_citation', url:'https://example.org' } },
    { type:'response.output_item.done', output_index:0, item:{ type:'web_search_call', status:'completed', action:{ sources:[{url:'https://example.org'}] } } },
    { type:'response.output_item.done', output_index:0, item:{ type:'web_search_call', status:'completed', action:{ sources:[{type:'api',name:'oai-weather'}] } } },
    { type:'response.content_part.done', part:{ type:'output_text', annotations:[{type:'url_citation',url:'https://example.org'}] } }
  ])('flushes the pending prefix on $type before further text or completion', async evidence => {
    const { send, fetch } = openStream()
    const append = vi.fn()
    const progress = vi.fn()
    const done = streamWebAnswer('test', 'm', '上海今天天气', signal, {append, progress})
    expect(fetch.mock.calls[0][1].headers.Accept).toBe('text/event-stream')
    send({type:'response.output_text.delta',output_index:1,delta:'第一'})
    send({type:'response.output_text.delta',output_index:1,delta:'段'})
    send({type:'response.output_text.annotation.added',annotation:{type:'url_citation',url:'javascript:invalid'}})
    await vi.waitFor(() => expect(progress).toHaveBeenCalledWith('正在核对联网来源'))
    expect(append).not.toHaveBeenCalled()
    send(evidence)
    await vi.waitFor(() => expect(append.mock.calls).toEqual([['第一段']]))
    send({type:'response.output_text.delta',output_index:1,delta:'第二段'})
    await vi.waitFor(() => expect(append).toHaveBeenLastCalledWith('第二段'))
    send({type:'response.output_text.done',output_index:1,text:'第一段第二段'})
    send({type:'response.completed',response:{status:'completed'}})
    expect((await done).content).toBe('第一段第二段')
    expect(append.mock.calls).toEqual([['第一段'],['第二段']])
  })

  it('displays completed output parts when a provider omits text deltas', async () => {
    const { send } = openStream()
    const append = vi.fn()
    const done = streamWebAnswer('test', 'm', '你好', signal, {append})
    send({type:'response.output_text.done',output_index:1,text:'你好'})
    await vi.waitFor(() => expect(append).toHaveBeenCalledWith('你好'))
    send({type:'response.output_item.done',output_index:1,item:{type:'message',content:[{text:'你好'}]}})
    send({type:'response.completed',response:{status:'completed'}})
    expect((await done).content).toBe('你好')
    expect(append).toHaveBeenCalledTimes(1)
  })

  it('preserves what was shown when the transport drops', async () => {
    const { send, close } = openStream()
    const append = vi.fn()
    const done = streamChat('test', 'm', [], signal, append)
    send({choices:[{delta:{content:'仅收到这些'}}]})
    await vi.waitFor(() => expect(append).toHaveBeenCalledWith('仅收到这些'))
    close()
    await expect(done).rejects.toThrow('中断')
  })
})

describe('web responses', () => {
  const {signal} = new AbortController()
  it('keeps the final answer, trusted citation URLs and usage in one streamed request', async () => {
    const annotation = { type:'url_citation', url:'https://vuejs.org/?utm_source=openai', title:'Vue' }
    const response = responses(
      {type:'response.output_item.added',output_index:0,item:{type:'message',phase:'commentary'}},
      {type:'response.output_text.delta',output_index:0,delta:'先查查'},
      {type:'response.web_search_call.searching'},
      {type:'response.web_search_call.completed'},
      {type:'response.output_text.delta',output_index:2,delta:'答案'},
      {type:'response.output_text.annotation.added',annotation},
      {type:'response.completed',response:{status:'completed',usage:{input_tokens:21,input_tokens_details:{cached_tokens:14},output_tokens:3},output:[
        {type:'message',phase:'commentary',content:[{text:'先查查'}]},
        {type:'web_search_call',action:{sources:[{url:'https://uncited.example/'}]}},
        {type:'message',phase:'final_answer',content:[{text:'答案',annotations:[annotation]}]}
      ]}}
    )
    response.headers.set('x-client-request-id','search-1')
    const fetch=vi.fn().mockResolvedValue(response)
    vi.stubGlobal('fetch',fetch)
    const append=vi.fn(), progress=vi.fn()
    const result=await streamWebAnswer('test','gpt-6.2-sol','查 Vue',signal,{append,progress,maxTokens:2048,effort:'high'})
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(fetch.mock.calls[0][0]).toBe('/v1/responses')
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toMatchObject({
      model:'gpt-6.2-sol',stream:true,store:false,input:'查 Vue',tool_choice:'auto',
      tools:[{type:'web_search'}],reasoning:{effort:'high'},max_output_tokens:2048
    })
    expect(append.mock.calls).toEqual([['答案']])
    expect(progress).toHaveBeenCalledTimes(2)
    expect(result).toEqual({content:'答案',searched:true,sources:[{title:'Vue',url:'https://vuejs.org/',snippet:'答案'}],
      usage:{input:7,cached:14,output:3},requestId:'search-1'})
  })

  it('recovers sources from completed items, even when the final event omits output',async()=>{
    const response = responses(
      {type:'response.output_item.done',output_index:0,item:{type:'web_search_call',action:{sources:[{url:'https://one.test'},{url:'javascript:x'}]}}},
      {type:'response.output_text.delta',output_index:1,delta:'ok'},
      {type:'response.completed',response:{status:'completed'}}
    )
    const fetch=vi.fn().mockResolvedValue(response)
    vi.stubGlobal('fetch',fetch)
    const result=await streamWebAnswer('test','m','q',signal)
    expect(result.content).toBe('ok')
    expect(result.sources.map(s=>s.url)).toEqual(['https://one.test/'])
    expect(JSON.parse(fetch.mock.calls[0][1].body)).not.toHaveProperty('reasoning')
  })

  it('streams a direct answer without reporting a search when no tool ran',async()=>{
    const response=responses(
      {type:'response.output_text.delta',delta:'你'},
      {type:'response.output_text.delta',delta:'好'},
      {type:'response.completed',response:{status:'completed',usage:{input_tokens:14,output_tokens:2}}}
    )
    const fetch=vi.fn().mockResolvedValue(response)
    vi.stubGlobal('fetch',fetch)
    const append=vi.fn(), progress=vi.fn()
    const result=await streamWebAnswer('test','m',[{role:'user',content:'你好'}],signal,{append,progress})
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(result).toMatchObject({content:'你好',searched:false,sources:[],usage:{input:14,output:2}})
    expect(append.mock.calls).toEqual([['你'],['好']])
    expect(progress).not.toHaveBeenCalled()
  })

  it.each(['上海今天的天气怎么样','明天北京会下雨吗？','请联网查一下这个版本','Weather in Shanghai today?'])('requires a cited search for %s in an enabled web turn',async question=>{
    const fetch=vi.fn().mockResolvedValue(Response.json({output:[{type:'message',content:[{text:'无法获取实时信息'}]}]}))
    vi.stubGlobal('fetch',fetch)
    await expect(streamWebAnswer('test','m',[{role:'user',content:question}],signal,{effort:'max'})).rejects.toThrow('联网来源')
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toMatchObject({
      tool_choice:'required',tools:[{type:'web_search'}],reasoning:{effort:'max'}
    })
  })

  it.each(['翻译“上海今天的天气怎么样”','今天不用联网查天气','你好'])('does not force a previous weather lookup onto %s',async question=>{
    const fetch=vi.fn().mockResolvedValue(Response.json({output:[{type:'message',content:[{text:'回答'}]}]}))
    vi.stubGlobal('fetch',fetch)
    const result=await streamWebAnswer('test','m',[
      {role:'user',content:'上海今天的天气怎么样'},{role:'assistant',content:'晴'},{role:'user',content:question}
    ],signal)
    expect(JSON.parse(fetch.mock.calls[0][1].body).tool_choice).toBe('auto')
    expect(result.searched).toBe(false)
  })

  it('accepts a completed hosted weather lookup without inventing a web link',async()=>{
    const tool={type:'web_search_call',status:'completed',action:{type:'search',sources:[{type:'api',name:'oai-weather'}]}}
    const answer='测试天气结果'
    const fetch=vi.fn().mockResolvedValue(responses(
      {type:'response.web_search_call.searching'},
      {type:'response.output_item.done',output_index:0,item:tool},
      {type:'response.output_text.delta',output_index:1,delta:answer},
      {type:'response.completed',response:{status:'completed',output:[tool,{type:'message',content:[{text:answer}]}],usage:{input_tokens:120,output_tokens:20}}}
    ))
    vi.stubGlobal('fetch',fetch)
    const result=await streamWebAnswer('test','m','上海今天的天气怎么样',signal)
    expect(result.searched).toBe(true)
    expect(result.sources).toEqual([{kind:'weather',title:'天气数据',snippet:answer}])
    expect(result.usage).toMatchObject({input:120,output:20})
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it('rejects unknown API evidence and withholds unverified live answers',async()=>{
    const append=vi.fn()
    const fetch=vi.fn().mockResolvedValue(responses(
      {type:'response.output_text.delta',delta:'未经查证'},
      {type:'response.completed',response:{output:[{type:'web_search_call',status:'completed',action:{sources:[{type:'api',name:'unknown'}]}}]}}
    ))
    vi.stubGlobal('fetch',fetch)
    await expect(streamWebAnswer('test','m','上海今天天气',signal,{append})).rejects.toThrow('联网来源')
    expect(append).not.toHaveBeenCalled()
  })

  it('keeps context, agent and raster attachments in a single Responses turn',async()=>{
    const fetch=vi.fn().mockResolvedValue(Response.json({
      output:[{type:'message',content:[{type:'output_text',text:'参考 [站点](https://example.org)'}]}]
    }))
    vi.stubGlobal('fetch',fetch)
    const image='data:image/jpeg;base64,/9j/2Q=='
    const history={role:'assistant' as const,content:'上轮回答',requestId:'do-not-send'}
    const result=await streamWebAnswer('test','m',[
      {role:'system',content:'请使用简短中文'},
      {role:'user',content:'上轮问题'},
      history,
      {role:'user',content:[{type:'text',text:'这张图呢？'},{type:'image_url',image_url:{url:image}}]}
    ],signal)
    expect(fetch).toHaveBeenCalledTimes(1)
    const [url,init]=fetch.mock.calls[0]
    expect(url).toBe('/v1/responses')
    expect(init).toMatchObject({signal,redirect:'error'})
    const body=JSON.parse(init.body)
    expect(body.instructions).toContain('请使用简短中文')
    expect(body.instructions).toContain('不要发送凭证')
    expect(body.input).toEqual([
      {type:'message',role:'user',content:[{type:'input_text',text:'上轮问题'}]},
      {type:'message',role:'assistant',content:[{type:'output_text',text:'上轮回答'}]},
      {type:'message',role:'user',content:[{type:'input_text',text:'这张图呢？'},{type:'input_image',image_url:image}]}
    ])
    expect(result).toMatchObject({searched:false,sources:[]})
  })

  it('blocks remote image redirects and non-raster image URLs before sending',async()=>{
    const fetch=vi.fn()
    vi.stubGlobal('fetch',fetch)
    for (const url of ['https://example.org/image','data:image/svg+xml;base64,AAAA','data:image/jpeg;base64,']){
      await expect(streamWebAnswer('test','m',[
        {role:'user',content:[{type:'image_url',image_url:{url}}]}
      ],signal)).rejects.toThrow('附件图片')
    }
    expect(fetch).not.toHaveBeenCalled()
  })

  it('retains tool results omitted from the final response and ignores commentary and unsafe links',async()=>{
    const response=responses(
      {type:'response.output_item.added',output_index:0,item:{type:'message',phase:'commentary'}},
      {type:'response.output_text.annotation.added',output_index:0,annotation:{type:'url_citation',url:'https://comment.test'}},
      {type:'response.output_item.added',output_index:1,item:{type:'web_search_call'}},
      {type:'response.web_search_call.in_progress'},
      {type:'response.web_search_call.searching'},
      {type:'response.web_search_call.completed'},
      {type:'response.output_item.done',output_index:1,item:{type:'web_search_call',status:'completed',action:{sources:[
        {url:'https://valid.test'}, {url:'javascript:alert(1)'}, {url:'https://bad:password@bad.test'}
      ]}}},
      {type:'response.completed',response:{output:[{type:'message',content:[{text:'答案'}]}]}}
    )
    vi.stubGlobal('fetch',vi.fn().mockResolvedValue(response))
    const progress=vi.fn()
    const result=await streamWebAnswer('test','m','q',signal,{progress})
    expect(progress.mock.calls).toEqual([['正在搜索网页'],['正在整理搜索结果']])
    expect(result.searched).toBe(true)
    expect(result.sources.map(s=>s.url)).toEqual(['https://valid.test/'])
  })

  it('distinguishes a busy gateway from an actual output limit',async()=>{
    const fetch=vi.fn()
      .mockResolvedValueOnce(responses({type:'response.failed',response:{error:{message:'The service is busy. Please retry later.'}}}))
      .mockResolvedValueOnce(Response.json({status:'incomplete',incomplete_details:{reason:'max_output_tokens'}}))
    vi.stubGlobal('fetch',fetch)
    await expect(streamWebAnswer('test','m','q',signal)).rejects.toThrow('模型繁忙')
    await expect(streamWebAnswer('test','m','q',signal)).rejects.toThrow('回复上限')
  })

  it('does not accept uncited searches, truncated streams or failed tools as web results',async()=>{
    const fetch=vi.fn()
      .mockResolvedValueOnce(responses({type:'response.completed',response:{output:[{type:'web_search_call',status:'completed'},{type:'message',content:[{text:'unverified'}]}]}}))
      .mockResolvedValueOnce(responses({type:'response.output_text.delta',delta:'partial'}))
      .mockResolvedValueOnce(responses({type:'response.failed'}))
      .mockResolvedValueOnce(responses({type:'response.web_search_call.failed'}))
      .mockResolvedValueOnce(Response.json({output:[{type:'web_search_call',status:'failed'},{type:'message',content:[{text:'unverified'}]}]}))
    vi.stubGlobal('fetch',fetch)
    for(const error of ['联网来源','中断','未完成','工具调用失败','工具调用失败']){
      await expect(streamWebAnswer('test','m','q',signal)).rejects.toThrow(error)
    }
    expect(fetch).toHaveBeenCalledTimes(5)
  })
})

describe('workspace chat', () => {
  it('decodes split utf-8, CRLF, comments, usage-only packets and the end marker', async () => {
    const append = vi.fn()
    const usage=await consumeChat(chunks(':ping\r\n\r\n'+event+'\r\n\r\ndata: {"choices":[],"usage":{"prompt_tokens":42,"completion_tokens":8}}\n\ndata: [DONE]'), append)
    expect(usage).toEqual({input:42,output:8})
    expect(append).toHaveBeenCalledTimes(1)
    expect(append).toHaveBeenCalledWith('你好')
  })
  it('accepts a final completion without a done marker', async () => {
    const append = vi.fn()
    await consumeChat(chunks(event+'\n\ndata: {"choices":[{"finish_reason":"stop"}]}'), append)
    expect(append).toHaveBeenCalledWith('你好')
  })
  it('reports truncated streams and gateway errors', async () => {
    await expect(consumeChat(chunks(event),vi.fn())).rejects.toThrow('中断')
    await expect(consumeChat(chunks('data: {"error":{}}'),vi.fn())).rejects.toThrow('异常')
    await expect(consumeChat(new Response('',{ status:403 }),vi.fn())).rejects.toThrow('无权')
  })
  it('accepts a non-streaming response', async () => {
    const append = vi.fn()
    const usage=await consumeChat(Response.json({choices:[{message:{content:'Hello'}}],usage:{prompt_tokens:3,completion_tokens:1}}), append)
    expect(usage).toEqual({input:3,output:1})
    expect(append).toHaveBeenCalledWith('Hello')
  })
  it('leaves missing or malformed usage blank and does not lose valid usage on a later packet', async () => {
    const invalid = 'data: {"choices":[],"usage":{"prompt_tokens":-1,"completion_tokens":2}}'
    expect(await consumeChat(chunks(event+'\n\n'+invalid+'\n\ndata: [DONE]'),vi.fn())).toBeUndefined()
    expect(await consumeChat(chunks(event+'\n\ndata: {"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":0}}\n\n'+invalid+'\n\ndata: [DONE]'),vi.fn())).toEqual({input:5,output:0})
  })
  it('uses the selected key on the same origin, refuses redirects and passes cancellation through', async () => {
    const response = chunks(event+'\n\ndata: [DONE]')
    response.headers.set('x-client-request-id','request-1')
    const fetch = vi.fn().mockResolvedValueOnce(Response.json({data:[{id:'a'},{id:'a'},{}]}))
      .mockResolvedValueOnce(response)
    vi.stubGlobal('fetch',fetch)
    const { signal } = new AbortController()
    expect(await getChatModels('test',signal)).toEqual(['a'])
    const result = await streamChat('test','a',[{role:'user',content:'Hi'}],signal,vi.fn())
    expect(result).toEqual({requestId:'request-1',usage:undefined})
    expect(JSON.parse(fetch.mock.calls[1][1].body).stream_options.include_usage).toBe(true)
    expect(JSON.parse(fetch.mock.calls[1][1].body)).not.toHaveProperty('reasoning_effort')
    for (const url of ['/v1/models','/v1/chat/completions']) {
      expect(fetch).toHaveBeenCalledWith(url,expect.objectContaining({
        headers:expect.objectContaining({Authorization:'Bearer test'}),signal,redirect:'error'
      }))
    }
  })
  it('sends explicit reasoning using the chat protocol without turning on web search',async()=>{
    const fetch=vi.fn().mockResolvedValue(chunks(event+'\n\ndata: [DONE]'))
    vi.stubGlobal('fetch',fetch)
    await streamChat('test','gpt-6',[],new AbortController().signal,vi.fn(),1024,'xhigh')
    const body=JSON.parse(fetch.mock.calls[0][1].body)
    expect(body.reasoning_effort).toBe('xhigh')
    expect(body).not.toHaveProperty('tools')
    expect(body).not.toHaveProperty('reasoning')
  })
})
