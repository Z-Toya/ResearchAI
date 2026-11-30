import { describe, expect, it } from 'vitest';
import { SseParser } from '@/services/sse';

describe('SseParser', () => {
  it('parses frames split across arbitrary chunk boundaries and CRLF', () => {
    const parser = new SseParser();

    const f1 = parser.feed('event: trace\r\ndata: {"step":1,"name":"任务');
    expect(f1).toHaveLength(0);

    const f2 = parser.feed('识别","status":"done"}\r\n\r\nevent: delta\ndata: {"text":"你好');
    expect(f2).toHaveLength(1);
    expect(f2[0]).toEqual({
      event: 'trace',
      data: '{"step":1,"name":"任务识别","status":"done"}',
    });

    const f3 = parser.feed('世界"}\n\n');
    expect(f3).toHaveLength(1);
    expect(f3[0]).toEqual({
      event: 'delta',
      data: '{"text":"你好世界"}',
    });
  });

  it('concatenates multi-line data fields and handles flush', () => {
    const parser = new SseParser();
    const frames = parser.feed('event: citations\ndata: {"citations":[\ndata: ]}\n\n');
    expect(frames).toHaveLength(1);
    expect(frames[0]?.data).toBe('{"citations":[\n]}');

    parser.feed('event: done\ndata: {"status":"completed"}');
    const flushed = parser.flush();
    expect(flushed).toHaveLength(1);
    expect(flushed[0]).toEqual({
      event: 'done',
      data: '{"status":"completed"}',
    });
  });
});
